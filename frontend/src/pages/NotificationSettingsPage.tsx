// pattern: Imperative Shell

import {useEffect, useMemo, useState, type ReactElement} from 'react';
import {Bell, CircleCheck, CircleX, Clock3, Inbox, MessageCircle, Send, Webhook, type LucideIcon} from 'lucide-react';
import type {WorkbenchApi} from '../data/workbench-api';
import {useConfigureNotificationRoute, useDispatchNotifications, useNotifications, useTestNotification} from '../data/workbench-query';
import {StatusBadge} from '../components/status-badge/StatusBadge';
import {EmptyNote, KpiStrip, PageHeader, Panel, QueryState, Switch} from '../components/page-kit/PageKit';
import {formatEntityId, formatEventTime} from '../domain/activity-presentation';
import {labelDisplayValue, labelErrorMessage, labelNotificationAdapter} from '../domain/display-labels';
import type {NotificationRouteView} from '../domain/workbench';
import shared from '../styles/workbench.module.css';
import styles from './NotificationSettingsPage.module.css';

type NotificationSettingsPageProps = Readonly<{api: WorkbenchApi; companyId: string}>;
type Adapter = 'local' | 'webhook' | 'qq_official';

const CHANNELS: ReadonlyArray<Readonly<{id: Adapter; name: string; detail: string; about: string; icon: LucideIcon}>> = [
  {id: 'local', name: '工作台', detail: '记录在 Polis 里，不对外发送', about: '本地通道只在工作台里记录通知，不发起任何外部请求。适合演示和调试。', icon: Inbox},
  {id: 'webhook', name: 'Webhook', detail: '推送到你的服务或 IM 机器人', about: '向你配置的地址发送 JSON POST。配置签名密钥后，会附带 X-Polis-Signature-256 签名头和时间戳。', icon: Webhook},
  {id: 'qq_official', name: 'QQ 机器人', detail: '通过 QQ 官方机器人推送', about: '按 QQ 官方 v2 API 实现：先在 bots.qq.com 换取 access_token，再向 api.sgroup.qq.com 发送消息。主动消息的额度受平台权限和风控限制。', icon: MessageCircle},
];

function channelState(route: NotificationRouteView | undefined): Readonly<{label: string; tone: 'success' | 'info' | 'neutral'}> {
  if (route === undefined) return {label: '未配置', tone: 'neutral'};
  return route.enabled ? {label: '已启用', tone: 'success'} : {label: '已配置 · 未启用', tone: 'info'};
}

export function NotificationSettingsPage({api, companyId}: NotificationSettingsPageProps): ReactElement {
  const query = useNotifications(api, companyId);
  const configure = useConfigureNotificationRoute(api, companyId);
  const test = useTestNotification(api, companyId);
  const dispatch = useDispatchNotifications(api, companyId);

  const [adapter, setAdapter] = useState<Adapter>('local');
  const [enabled, setEnabled] = useState(false);
  const [destination, setDestination] = useState('local://workbench');
  const [webhookSecret, setWebhookSecret] = useState('');
  const [clearWebhookSecret, setClearWebhookSecret] = useState(false);
  const [qqAppId, setQqAppId] = useState('');
  const [qqAppSecret, setQqAppSecret] = useState('');
  const [clearQqSecret, setClearQqSecret] = useState(false);
  const [qqTargetKind, setQqTargetKind] = useState<'user' | 'group'>('user');
  const [liaison,setLiaison]=useState(false);
  const [qqSandbox, setQqSandbox] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [messageTone, setMessageTone] = useState<'status' | 'error'>('status');

  const routesByAdapter = useMemo(() => {
    const map = new Map<Adapter, NotificationRouteView>();
    for (const route of query.data?.routes ?? []) {
      if (route.adapter === 'local' || route.adapter === 'webhook' || route.adapter === 'qq_official') map.set(route.adapter, route);
    }
    return map;
  }, [query.data]);

  // Load the selected channel's saved route into the form. Webhook/QQ targets are never
  // echoed back by the API, so those fields start empty and must be re-entered to change.
  useEffect(() => {
    const route = routesByAdapter.get(adapter);
    setWebhookSecret('');
    setClearWebhookSecret(false);
    setQqAppSecret('');
    setClearQqSecret(false);
    if (route === undefined) {
      setEnabled(false);
      setDestination(adapter === 'local' ? 'local://workbench' : '');
      if (adapter === 'qq_official') {
        setQqAppId('');
        setQqTargetKind('user');
        setQqSandbox(false);
      }
      return;
    }
    setEnabled(route.enabled);
    setDestination(adapter === 'local' ? route.destination || 'local://workbench' : '');
    if (adapter === 'qq_official') {
      const config = route.config as {appId?: unknown; targetKind?: unknown; sandbox?: unknown; liaison?: boolean};
      setQqAppId(typeof config.appId === 'string' ? config.appId : '');
      setQqTargetKind(config.targetKind === 'group' ? 'group' : 'user');
      setQqSandbox(config.sandbox === true);
      setLiaison(config.liaison === true);
    }
  }, [adapter, routesByAdapter]);

  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="公司 / 通知" title="对外通知" /><QueryState label="正在读取通知配置" query={query} /></div>;

  const {deliveries, pendingIntentCount} = query.data;
  const currentRoute = routesByAdapter.get(adapter) ?? null;
  const secretConfigured = currentRoute?.secretConfigured ?? false;
  const channel = CHANNELS.find(item => item.id === adapter) ?? CHANNELS[0];
  const enabledCount = [...routesByAdapter.values()].filter(route => route.enabled).length;
  const busy = configure.isPending || test.isPending || dispatch.isPending;
  const delivered = deliveries.filter(delivery => delivery.state === 'delivered').length;
  const failed = deliveries.filter(delivery => delivery.errorCode !== null).length;

  function report(tone: 'status' | 'error', text: string): void {
    setMessageTone(tone);
    setMessage(text);
  }

  async function saveRoute(): Promise<void> {
    setMessage(null);
    try {
      const requestId = `notification-route-${companyId}-${adapter}-${Date.now()}`;
      if (adapter === 'local') {
        await configure.mutateAsync({adapter, destination: destination.trim() || 'local://workbench', enabled, config: {}, requestId});
      } else if (adapter === 'webhook') {
        const url = destination.trim();
        if (url === '') throw new Error('请填写 Webhook 地址（已保存的地址不会回显）');
        await configure.mutateAsync({adapter, destination: url, enabled, config: {}, secret: webhookSecret.trim() || undefined, clearSecret: clearWebhookSecret || undefined, requestId});
        setWebhookSecret('');
        setClearWebhookSecret(false);
      } else {
        const target = destination.trim();
        const appId = qqAppId.trim();
        if (appId === '') throw new Error('请填写 QQ 机器人 AppID');
        if (target === '') throw new Error('请填写目标 OpenID（已保存的目标不会回显）');
        await configure.mutateAsync({adapter, destination: target, enabled, config: {appId, targetKind: qqTargetKind, sandbox: qqSandbox, liaison:liaison && qqTargetKind==='user'}, secret: qqAppSecret.trim() || undefined, clearSecret: clearQqSecret || undefined, requestId});
        setQqAppSecret('');
        setClearQqSecret(false);
      }
      report('status', `${channel.name}通道已保存${enabled ? '并启用' : '，当前未启用'}。`);
    } catch (error) {
      report('error', error instanceof Error ? `保存失败：${labelErrorMessage(error.message)}` : '保存失败');
    }
  }

  async function sendTest(): Promise<void> {
    setMessage(null);
    try {
      const result = await test.mutateAsync({adapter, requestId: `notification-test-${companyId}-${adapter}-${Date.now()}`});
      report('status', `测试通知已发往${labelNotificationAdapter(result.adapter)}：${labelDisplayValue(result.state)}。`);
    } catch (error) {
      report('error', error instanceof Error ? `测试失败：${labelErrorMessage(error.message)}` : '测试失败');
    }
  }

  async function dispatchPending(): Promise<void> {
    setMessage(null);
    try {
      const result = await dispatch.mutateAsync({requestId: `notification-dispatch-${companyId}-${Date.now()}`});
      report('status', `已处理 ${result.intents} 条待发送通知：投递 ${result.dispatched} 次，成功 ${result.delivered}，失败 ${result.failed}。`);
    } catch (error) {
      report('error', error instanceof Error ? `处理失败：${labelErrorMessage(error.message)}` : '处理失败');
    }
  }

  return <div className={shared.viewStack} data-od-id="notification-settings-view">
    <PageHeader actions={<StatusBadge label={enabledCount === 0 ? '未启用通道' : `${enabledCount} 个通道已启用`} tone={enabledCount > 0 ? 'success' : 'neutral'} />} eyebrow="公司 / 通知" title="对外通知" />
    <p className={styles.lead}>员工卡住、需要你决定或使命完成时，Polis 会通过这里的通道通知你。</p>

    <KpiStrip items={[
      {label: '待发送', value: String(pendingIntentCount), hint: pendingIntentCount > 0 ? '等待投递' : '没有积压', icon: Clock3, tone: pendingIntentCount > 0 ? 'alert' : undefined},
      {label: '投递记录', value: String(deliveries.length), icon: Send},
      {label: '成功', value: String(delivered), icon: CircleCheck, tone: delivered > 0 ? 'success' : undefined},
      {label: '失败', value: String(failed), icon: CircleX},
    ]} />

    <div aria-label="通知通道" className={styles.channels} role="radiogroup">
      {CHANNELS.map(item => {
        const state = channelState(routesByAdapter.get(item.id));
        return <button aria-checked={adapter === item.id} className={styles.channel} key={item.id} onClick={() => { setAdapter(item.id); setMessage(null); }} role="radio" type="button">
          <span aria-hidden="true" className={styles.channelIcon} data-adapter={item.id}><item.icon size={20} /></span>
          <span className={styles.channelText}><strong>{item.name}</strong><small>{item.detail}</small></span>
          <StatusBadge compact label={state.label} tone={state.tone} />
        </button>;
      })}
    </div>

    <Panel title={`${channel.name}设置`}>
      <p className={styles.about}>{channel.about}</p>
      <div className={styles.form}>
        <Switch checked={enabled} hint="启用后会参与待发送通知的自动和手动投递。" label="启用这个通道" onChange={setEnabled} />

        <div className={styles.fieldGrid}>
          {adapter === 'local' ? <label className={shared.formLabel}>目标地址<input className={shared.formField} onChange={event => setDestination(event.target.value)} placeholder="local://workbench" value={destination} /></label> : null}

          {adapter === 'webhook' ? <>
            <label className={shared.formLabel}>Webhook 地址<input className={shared.formField} onChange={event => setDestination(event.target.value)} placeholder={currentRoute === null ? 'https://example.com/hooks/polis' : '已保存，重新填写才会修改'} spellCheck={false} value={destination} /></label>
            <label className={shared.formLabel}>签名密钥（可选）<input autoComplete="off" className={shared.formField} onChange={event => { setWebhookSecret(event.target.value); setClearWebhookSecret(false); }} placeholder={secretConfigured && !clearWebhookSecret ? '已保存，留空则不修改' : '留空则不签名'} type="password" value={webhookSecret} /><span className={shared.formHint}>HMAC-SHA256，只保存在本机。</span></label>
          </> : null}

          {adapter === 'qq_official' ? <>
            <label className={shared.formLabel}>AppID<input className={shared.formField} onChange={event => {setQqAppId(event.target.value); setLiaison(false);}} placeholder="QQ 开放平台机器人 AppID" spellCheck={false} value={qqAppId} /></label>
            <label className={shared.formLabel}>AppSecret<input autoComplete="off" className={shared.formField} onChange={event => { setQqAppSecret(event.target.value); setClearQqSecret(false); }} placeholder={secretConfigured && !clearQqSecret ? '已保存，留空则不修改' : '粘贴 AppSecret'} type="password" value={qqAppSecret} /><span className={shared.formHint}>只保存在本机，不会回显。</span></label>
            <label className={shared.formLabel}>发给谁
              <select className={shared.formField} onChange={event => setQqTargetKind(event.target.value as 'user' | 'group')} value={qqTargetKind}>
                <option value="user">单个用户（openid）</option>
                <option value="group">群聊（group_openid）</option>
              </select>
            </label>
            <label className={shared.formLabel}>目标 OpenID<input className={shared.formField} onChange={event => {setDestination(event.target.value); setLiaison(false);}} placeholder={currentRoute === null ? '用户或群的 OpenID' : '已保存，重新填写才会修改'} spellCheck={false} value={destination} /></label>
          </> : null}
        </div>

        {adapter === 'qq_official' && qqTargetKind==='user' && <label className={shared.checkboxLabel}><input type="checkbox" checked={liaison} onChange={e=>setLiaison(e.target.checked)} /><span>老板联络 Agent<span className={shared.checkboxHint}>授权此 OpenID 私聊下达任务。发送“状态”或“@员工姓名 指导内容”。{liaison && String((query.data.routes.find(r=>r.adapter==='qq_official')?.config as {liaisonState?:string})?.liaisonState ?? '')}</span></span></label>}
        {adapter === 'qq_official' ? <label className={shared.checkboxLabel}><input checked={qqSandbox} onChange={event => setQqSandbox(event.target.checked)} type="checkbox" /><span>使用沙箱环境<span className={shared.checkboxHint}>sandbox.api.sgroup.qq.com</span></span></label> : null}
        {adapter === 'webhook' && secretConfigured ? <label className={shared.checkboxLabel}><input checked={clearWebhookSecret} onChange={event => { setClearWebhookSecret(event.target.checked); if (event.target.checked) setWebhookSecret(''); }} type="checkbox" />清除已保存的签名密钥</label> : null}
        {adapter === 'qq_official' && secretConfigured ? <label className={shared.checkboxLabel}><input checked={clearQqSecret} onChange={event => { setClearQqSecret(event.target.checked); if (event.target.checked) setQqAppSecret(''); }} type="checkbox" />清除已保存的 AppSecret</label> : null}

        {message === null ? null : <p className={messageTone === 'error' ? shared.formError : styles.notice} role={messageTone === 'error' ? 'alert' : 'status'}>{message}</p>}

        <div className={styles.actions}>
          <button className={styles.secondaryButton} disabled={busy || currentRoute === null} onClick={() => { void sendTest(); }} title={currentRoute === null ? '请先保存这个通道' : '用已保存的配置发送一条测试通知'} type="button"><Send aria-hidden="true" size={14} />{test.isPending ? '正在发送…' : '发送测试'}</button>
          <button className={shared.commandButton} disabled={busy} onClick={() => { void saveRoute(); }} type="button">{configure.isPending ? '正在保存…' : '保存'}</button>
        </div>
      </div>
    </Panel>

    <Panel actions={<button className={styles.secondaryButton} disabled={busy || pendingIntentCount === 0} onClick={() => { void dispatchPending(); }} title={pendingIntentCount > 0 ? '把待发送通知投递到已启用的通道' : '没有待发送通知'} type="button"><Bell aria-hidden="true" size={14} />{dispatch.isPending ? '正在处理…' : `立即投递${pendingIntentCount > 0 ? `（${pendingIntentCount}）` : ''}`}</button>} meta={`${deliveries.length} 条`} title="投递记录">
      {deliveries.length === 0 ? <EmptyNote>还没有投递记录。启用一个通道并发送测试，这里就会出现第一条。</EmptyNote> : <ul className={styles.deliveries}>
        {deliveries.map(delivery => {
          const item = CHANNELS.find(entry => entry.id === delivery.adapter);
          const ok = delivery.errorCode === null && delivery.state === 'delivered';
          return <li data-state={delivery.errorCode !== null ? 'failed' : ok ? 'delivered' : 'pending'} key={delivery.deliveryId}>
            <span aria-hidden="true" className={styles.channelIcon} data-adapter={delivery.adapter} data-size="sm">{item === undefined ? <Bell size={15} /> : <item.icon size={15} />}</span>
            <div className={styles.deliveryBody}>
              <strong>{item?.name ?? labelNotificationAdapter(delivery.adapter)} · {labelDisplayValue(delivery.state)}</strong>
              <span>{formatEventTime(delivery.createdAt)} · 投递 {formatEntityId(delivery.deliveryId)} · 意图 {formatEntityId(delivery.intentId)}</span>
            </div>
            {delivery.errorCode === null ? <StatusBadge compact label={ok ? '成功' : '处理中'} tone={ok ? 'success' : 'info'} /> : <StatusBadge compact label={delivery.errorCode} tone="danger" />}
          </li>;
        })}
      </ul>}
    </Panel>
  </div>;
}
