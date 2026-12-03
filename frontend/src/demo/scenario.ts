// pattern: Functional Core

/*
 * Scripted demo scenario: one fictional AI company shipping one mission.
 *
 * Everything the demo shows comes from this file. Edit names, models, copy and
 * timing here; the engine and views have no scenario-specific knowledge.
 * `at` is in playback seconds (1× speed). Events must be sorted by `at`.
 */

export type PhaseId = 'plan' | 'build' | 'verify' | 'ship';

export type DemoEmployee = Readonly<{
  id: string;
  name: string;
  title: string;
  focus: string;
  model: string;
  epoch: number;
  managerId: string | null;
  initials: string;
  hue: number;
  /** Position on the org canvas, in percent of width / height. */
  pos: Readonly<{x: number; y: number}>;
}>;

export type DemoTask = Readonly<{id: string; title: string; ownerId: string; phase: PhaseId}>;

export type PreviewLine = Readonly<{kind: 'h' | 'p' | 'add' | 'del' | 'ctx'; text: string}>;

export type DemoArtifact = Readonly<{
  id: string;
  kind: 'pr' | 'doc' | 'test' | 'report' | 'release';
  title: string;
  byId: string;
  reviewerId: string | null;
  taskId: string;
  summary: string;
  stat: string;
  cost: number;
  minutes: number;
  preview: ReadonlyArray<PreviewLine>;
}>;

export type DemoDecisionOption = Readonly<{id: string; label: string; primary?: boolean}>;

export type DemoDecision = Readonly<{
  id: string;
  /** Short label for timeline markers and chapter jumps. */
  chapter: string;
  requesterId: string;
  title: string;
  detail: string;
  impact: string;
  options: ReadonlyArray<DemoDecisionOption>;
}>;

export type DemoModelSwap = Readonly<{
  id: string;
  chapter: string;
  employeeId: string;
  fromModel: string;
  toModel: string;
  reason: string;
  carried: ReadonlyArray<Readonly<{label: string; value: string}>>;
  epochTo: number;
}>;

type EventBase = Readonly<{
  at: number;
  /** Only applies when the named decision was resolved with this option. */
  when?: Readonly<{decision: string; option: string}>;
  cost?: number;
}>;

export type DemoEvent = EventBase & (
  | Readonly<{kind: 'phase'; phase: PhaseId}>
  | Readonly<{kind: 'note'; by: string; text: string}>
  | Readonly<{kind: 'task_start'; task: string; text: string}>
  | Readonly<{kind: 'task_done'; task: string; text: string}>
  | Readonly<{kind: 'handoff'; from: string; to: string; text: string}>
  | Readonly<{kind: 'message'; from: string; to: string; text: string; alert?: boolean}>
  | Readonly<{kind: 'artifact'; artifact: string; text: string}>
  | Readonly<{kind: 'review_start'; by: string; task: string; text: string}>
  | Readonly<{kind: 'review'; by: string; task: string; verdict: 'approved' | 'changes'; text: string}>
  | Readonly<{kind: 'decision'; decision: string}>
  | Readonly<{kind: 'model_swap'; swap: string}>
  | Readonly<{kind: 'mission_done'; text: string}>
);

export type DemoScenario = Readonly<{
  company: Readonly<{name: string; initials: string; tagline: string}>;
  mission: Readonly<{title: string; goal: string}>;
  phases: ReadonlyArray<Readonly<{id: PhaseId; label: string}>>;
  clock: Readonly<{startMinutes: number; minutesPerSecond: number}>;
  duration: number;
  employees: ReadonlyArray<DemoEmployee>;
  tasks: ReadonlyArray<DemoTask>;
  artifacts: ReadonlyArray<DemoArtifact>;
  decisions: ReadonlyArray<DemoDecision>;
  swaps: ReadonlyArray<DemoModelSwap>;
  events: ReadonlyArray<DemoEvent>;
}>;

export const demoScenario: DemoScenario = {
  company: {name: '北辰软件', initials: '北', tagline: '一家由 6 名 AI 员工组成的软件公司'},
  mission: {
    title: '上线团队版订阅计费',
    goal: '让「北辰笔记」支持按席位月付：定价页、计费接口、端到端测试、灰度发布，今天上线。',
  },
  phases: [
    {id: 'plan', label: '规划'},
    {id: 'build', label: '开发'},
    {id: 'verify', label: '测试与审查'},
    {id: 'ship', label: '发布'},
  ],
  clock: {startMinutes: 9 * 60, minutesPerSecond: 2},
  duration: 140,

  employees: [
    {id: 'atlas', name: 'Atlas', title: '规划负责人', focus: '拆解目标 · 排期 · 协调', model: 'Luna 5.6', epoch: 7, managerId: null, initials: 'A', hue: 215, pos: {x: 40, y: 44}},
    {id: 'sentinel', name: 'Sentinel', title: '独立审查', focus: '代码与安全审查', model: 'Nova 6', epoch: 5, managerId: null, initials: 'S', hue: 280, pos: {x: 86, y: 44}},
    {id: 'forge', name: 'Forge', title: '后端工程师', focus: '计费接口 · 数据库', model: 'Luna 5.6', epoch: 3, managerId: 'atlas', initials: 'F', hue: 25, pos: {x: 11, y: 82}},
    {id: 'pixel', name: 'Pixel', title: '前端工程师', focus: '定价页 · 结算流程', model: 'Orion 3', epoch: 4, managerId: 'atlas', initials: 'P', hue: 330, pos: {x: 32, y: 82}},
    {id: 'probe', name: 'Probe', title: '测试工程师', focus: '端到端测试 · 压测', model: 'Orion 3', epoch: 2, managerId: 'atlas', initials: 'Q', hue: 160, pos: {x: 53, y: 82}},
    {id: 'relay', name: 'Relay', title: '发布工程师', focus: '部署 · 监控 · 回滚', model: 'Nova 6', epoch: 6, managerId: 'atlas', initials: 'R', hue: 45, pos: {x: 74, y: 82}},
  ],

  tasks: [
    {id: 't-plan', title: '拆解计费需求并排期', ownerId: 'atlas', phase: 'plan'},
    {id: 't-api', title: '席位计费接口', ownerId: 'forge', phase: 'build'},
    {id: 't-ui', title: '定价页与结算流程', ownerId: 'pixel', phase: 'build'},
    {id: 't-test', title: '端到端测试与压测', ownerId: 'probe', phase: 'verify'},
    {id: 't-ship', title: '灰度发布与监控', ownerId: 'relay', phase: 'ship'},
    {id: 't-docs', title: '帮助文档与更新日志', ownerId: 'atlas', phase: 'ship'},
  ],

  artifacts: [
    {
      id: 'a-plan', kind: 'doc', title: '计费需求拆解与排期', byId: 'atlas', reviewerId: null, taskId: 't-plan',
      summary: '把使命拆成 6 个任务，标出 3 条依赖和 2 个需要人决定的节点。', stat: '6 个任务 · 3 条依赖', cost: 1.8, minutes: 14,
      preview: [
        {kind: 'h', text: '目标'},
        {kind: 'p', text: '团队版按席位月付，支持中途增减席位并按日折算，今天 14:00 前上线。'},
        {kind: 'h', text: '任务'},
        {kind: 'p', text: '1. 席位计费接口（Forge） 2. 定价页与结算流程（Pixel） 3. 端到端测试与压测（Probe） 4. 灰度发布（Relay） 5. 文档（Atlas）'},
        {kind: 'h', text: '需要人决定'},
        {kind: 'p', text: '支付沙箱联调超出自动审批额度；生产发布需要批准。'},
      ],
    },
    {
      id: 'a-api', kind: 'pr', title: 'PR #142 席位计费接口', byId: 'forge', reviewerId: 'sentinel', taskId: 't-api',
      summary: '订阅、席位变更与按日折算；新增两张表和 9 个接口测试。', stat: '+412 −37 · 14 个文件', cost: 9.6, minutes: 96,
      preview: [
        {kind: 'ctx', text: 'internal/billing/service.go'},
        {kind: 'add', text: 'func (s *Service) ChangeSeats(ctx context.Context, teamID string, seats int) (*Invoice, error) {'},
        {kind: 'add', text: '	if seats < 1 {'},
        {kind: 'add', text: '		return nil, ErrInvalidSeats'},
        {kind: 'add', text: '	}'},
        {kind: 'add', text: '	sub, err := s.repo.LockSubscription(ctx, teamID)'},
        {kind: 'add', text: '	if err != nil {'},
        {kind: 'add', text: '		return nil, err'},
        {kind: 'add', text: '	}'},
        {kind: 'add', text: '	amount := prorate(sub.PricePerSeat, seats-sub.Seats, sub.PeriodEnd, s.clock.Now())'},
        {kind: 'del', text: '	// TODO: seat changes are billed next period'},
        {kind: 'add', text: '	return s.invoices.Create(ctx, sub, amount)'},
        {kind: 'add', text: '}'},
      ],
    },
    {
      id: 'a-ui', kind: 'pr', title: 'PR #143 定价页与结算流程', byId: 'pixel', reviewerId: 'sentinel', taskId: 't-ui',
      summary: '三档定价、席位选择器、结算确认与账单预览。', stat: '+688 −120 · 21 个文件', cost: 8.2, minutes: 88,
      preview: [
        {kind: 'ctx', text: 'web/src/pricing/SeatPicker.tsx'},
        {kind: 'add', text: 'export function SeatPicker({value, onChange}: Props) {'},
        {kind: 'add', text: '  const preview = useProrationPreview(value);'},
        {kind: 'add', text: '  return <Stepper min={1} max={500} value={value} onChange={onChange}'},
        {kind: 'add', text: '    hint={`本期补差价 ${formatMoney(preview.amount)}`} />;'},
        {kind: 'add', text: '}'},
      ],
    },
    {
      id: 'a-fix', kind: 'pr', title: 'PR #142 修订：折算精度', byId: 'forge', reviewerId: 'sentinel', taskId: 't-api',
      summary: '改用整数分计算按日折算，消除 1 分钱舍入误差；补 12 个边界用例。由切换后的模型完成。', stat: '+46 −12 · 3 个文件', cost: 2.1, minutes: 18,
      preview: [
        {kind: 'ctx', text: 'internal/billing/prorate.go'},
        {kind: 'del', text: '	return price * float64(days) / float64(periodDays)'},
        {kind: 'add', text: '	cents := price.Cents() * int64(days)'},
        {kind: 'add', text: '	return Money(roundHalfEven(cents, int64(periodDays)))'},
      ],
    },
    {
      id: 'a-test', kind: 'test', title: '端到端测试报告', byId: 'probe', reviewerId: null, taskId: 't-test',
      summary: '128 个用例全部通过；发现并修复 1 个并发重复扣费问题；2000 并发压测达标。', stat: '128/128 通过 · P95 182ms', cost: 4.4, minutes: 41,
      preview: [
        {kind: 'h', text: '结果'},
        {kind: 'p', text: '端到端 128/128 通过；压测 2000 并发，P95 182ms，错误率 0。'},
        {kind: 'h', text: '发现的问题'},
        {kind: 'p', text: '并发升级席位时约 1/500 概率重复扣费。Forge 加行级锁修复，回归通过。'},
      ],
    },
    {
      id: 'a-review', kind: 'report', title: '安全审查报告', byId: 'sentinel', reviewerId: null, taskId: 't-test',
      summary: '覆盖鉴权、金额计算、幂等与日志脱敏。', stat: '0 个高危 · 2 条建议已采纳', cost: 3.1, minutes: 22,
      preview: [
        {kind: 'h', text: '结论'},
        {kind: 'p', text: '无高危问题。建议：支付回调增加签名时间窗；账单日志脱敏卡号后四位以外字段。两条均已采纳。'},
      ],
    },
    {
      id: 'a-release', kind: 'release', title: '发布记录 v2.8.0', byId: 'relay', reviewerId: null, taskId: 't-ship',
      summary: '按批准的方式发布并持续监控 30 分钟，回滚预案就绪。', stat: '错误率 0.02% · 无回滚', cost: 1.6, minutes: 30,
      preview: [
        {kind: 'h', text: '发布'},
        {kind: 'p', text: 'v2.8.0 · 计费服务 3 个实例滚动更新 · 数据库迁移 2 个，可回滚。'},
        {kind: 'h', text: '监控'},
        {kind: 'p', text: '错误率 0.02%，支付成功率 99.6%，首批团队已完成升级。'},
      ],
    },
    {
      id: 'a-docs', kind: 'doc', title: '帮助文档与更新日志', byId: 'atlas', reviewerId: null, taskId: 't-docs',
      summary: '更新 4 篇帮助文章，发布 v2.8.0 更新日志。', stat: '4 篇文章', cost: 1.2, minutes: 12,
      preview: [
        {kind: 'h', text: '更新日志 v2.8.0'},
        {kind: 'p', text: '新增团队版：按席位月付，随时增减席位，按日折算。'},
      ],
    },
  ],

  decisions: [
    {
      id: 'd-budget', chapter: '审批预算', requesterId: 'forge', title: '接入真实支付沙箱需要额外预算',
      detail: 'Forge 想用支付服务商沙箱做真实联调，预计新增 ¥38 调用费，超出这个使命的自动审批额度（¥20）。',
      impact: '影响：计费接口能否在真实网关上验证',
      options: [{id: 'approve', label: '批准 ¥38', primary: true}, {id: 'mock', label: '改用模拟网关'}],
    },
    {
      id: 'd-release', chapter: '批准上线', requesterId: 'relay', title: '发布 v2.8.0 到生产环境',
      detail: '测试 128/128 通过，安全审查无高危问题。Relay 请求发布到生产。',
      impact: '影响：所有付费团队',
      options: [{id: 'canary', label: '先灰度 10%', primary: true}, {id: 'full', label: '直接全量发布'}],
    },
  ],

  swaps: [
    {
      id: 's-forge', chapter: '模型交接', employeeId: 'forge', fromModel: 'Luna 5.6', toModel: 'Nova 6',
      reason: 'Luna 服务商最近 5 分钟超时率升到 38%。Polis 自动为 Forge 换用 Nova 6，工作不中断。',
      carried: [
        {label: '长期记忆', value: '214 条'},
        {label: '进行中任务', value: 'PR #142 修订'},
        {label: '未完成责任', value: '3 项'},
        {label: '审查意见', value: '2 条'},
        {label: '工作区与分支', value: 'billing/seats'},
      ],
      epochTo: 4,
    },
  ],

  events: [
    {at: 0, kind: 'phase', phase: 'plan'},
    {at: 1, kind: 'note', by: 'atlas', text: 'Atlas 接收使命：上线团队版订阅计费'},
    {at: 3, kind: 'task_start', task: 't-plan', text: 'Atlas 开始拆解需求'},
    {at: 10, kind: 'artifact', artifact: 'a-plan', text: 'Atlas 产出《计费需求拆解与排期》'},
    {at: 11, kind: 'task_done', task: 't-plan', text: '需求拆解完成：6 个任务、3 条依赖'},

    {at: 12, kind: 'phase', phase: 'build'},
    {at: 13, kind: 'handoff', from: 'atlas', to: 'forge', text: 'Atlas 把「席位计费接口」交给 Forge'},
    {at: 14, kind: 'task_start', task: 't-api', text: 'Forge 开始实现席位计费接口'},
    {at: 16, kind: 'handoff', from: 'atlas', to: 'pixel', text: 'Atlas 把「定价页与结算流程」交给 Pixel'},
    {at: 17, kind: 'task_start', task: 't-ui', text: 'Pixel 开始搭建定价页'},
    {at: 22, kind: 'message', from: 'pixel', to: 'forge', text: 'Pixel 问 Forge：中途加席位是否按日折算？'},
    {at: 25, kind: 'message', from: 'forge', to: 'pixel', text: 'Forge：按日折算，接口会返回 prorationAmount'},
    {at: 30, kind: 'note', by: 'forge', text: 'Forge 完成数据库迁移：subscriptions、seat_changes', cost: 1.2},
    {at: 36, kind: 'note', by: 'pixel', text: 'Pixel 完成三档定价布局和席位选择器', cost: 1.4},
    {at: 40, kind: 'decision', decision: 'd-budget'},
    {at: 42, kind: 'note', by: 'forge', text: '真实支付沙箱联调通过：开通、加席位、退款全部验证', cost: 38, when: {decision: 'd-budget', option: 'approve'}},
    {at: 42, kind: 'note', by: 'forge', text: '模拟网关联调通过：开通、加席位、退款全部验证', when: {decision: 'd-budget', option: 'mock'}},
    {at: 46, kind: 'artifact', artifact: 'a-api', text: 'Forge 提交 PR #142 席位计费接口'},
    {at: 47, kind: 'review_start', by: 'sentinel', task: 't-api', text: 'Sentinel 开始审查 PR #142'},
    {at: 50, kind: 'artifact', artifact: 'a-ui', text: 'Pixel 提交 PR #143 定价页与结算流程'},
    {at: 54, kind: 'review', by: 'sentinel', task: 't-api', verdict: 'changes', text: 'Sentinel 要求修改 PR #142：按日折算有 1 分钱舍入误差'},
    {at: 55, kind: 'task_start', task: 't-api', text: 'Forge 开始修订折算精度'},
    {at: 58, kind: 'review_start', by: 'sentinel', task: 't-ui', text: 'Sentinel 开始审查 PR #143'},
    {at: 62, kind: 'model_swap', swap: 's-forge'},
    {at: 64, kind: 'note', by: 'forge', text: 'Forge（Nova 6）读取交接记忆，从中断处继续修订'},
    {at: 66, kind: 'review', by: 'sentinel', task: 't-ui', verdict: 'approved', text: 'Sentinel 批准 PR #143'},
    {at: 67, kind: 'task_done', task: 't-ui', text: '定价页与结算流程完成'},
    {at: 72, kind: 'artifact', artifact: 'a-fix', text: 'Forge 提交 PR #142 修订：折算精度'},
    {at: 73, kind: 'review_start', by: 'sentinel', task: 't-api', text: 'Sentinel 复审 PR #142'},
    {at: 78, kind: 'review', by: 'sentinel', task: 't-api', verdict: 'approved', text: 'Sentinel 批准 PR #142：误差已修复，新增 12 个边界用例'},
    {at: 79, kind: 'task_done', task: 't-api', text: '席位计费接口完成'},

    {at: 80, kind: 'phase', phase: 'verify'},
    {at: 81, kind: 'handoff', from: 'atlas', to: 'probe', text: 'Atlas 安排 Probe 做端到端测试与压测'},
    {at: 82, kind: 'task_start', task: 't-test', text: 'Probe 开始端到端测试'},
    {at: 88, kind: 'note', by: 'probe', text: 'Probe 正在运行 128 个端到端用例', cost: 1.1},
    {at: 94, kind: 'message', from: 'probe', to: 'forge', text: 'Probe 发现：并发加席位时约 1/500 重复扣费', alert: true},
    {at: 97, kind: 'message', from: 'forge', to: 'probe', text: 'Forge：已加行级锁修复并推送'},
    {at: 100, kind: 'note', by: 'probe', text: 'Probe 回归通过；2000 并发压测 P95 182ms', cost: 2},
    {at: 104, kind: 'artifact', artifact: 'a-test', text: 'Probe 产出《端到端测试报告》'},
    {at: 105, kind: 'task_done', task: 't-test', text: '测试完成：128/128 通过'},
    {at: 106, kind: 'artifact', artifact: 'a-review', text: 'Sentinel 产出《安全审查报告》'},

    {at: 108, kind: 'phase', phase: 'ship'},
    {at: 109, kind: 'handoff', from: 'atlas', to: 'relay', text: 'Atlas 请 Relay 准备发布'},
    {at: 110, kind: 'task_start', task: 't-ship', text: 'Relay 准备发布 v2.8.0'},
    {at: 114, kind: 'decision', decision: 'd-release'},
    {at: 116, kind: 'note', by: 'relay', text: 'Relay 灰度发布到 10% 的团队', when: {decision: 'd-release', option: 'canary'}},
    {at: 116, kind: 'note', by: 'relay', text: 'Relay 全量发布到所有团队', when: {decision: 'd-release', option: 'full'}},
    {at: 122, kind: 'note', by: 'relay', text: '灰度 6 分钟：错误率 0.02%，扩大到 100%', when: {decision: 'd-release', option: 'canary'}},
    {at: 122, kind: 'note', by: 'relay', text: '全量 6 分钟：错误率 0.02%，首批团队已完成升级', when: {decision: 'd-release', option: 'full'}},
    {at: 126, kind: 'artifact', artifact: 'a-release', text: 'Relay 产出《发布记录 v2.8.0》'},
    {at: 127, kind: 'task_done', task: 't-ship', text: '发布完成，监控正常'},
    {at: 128, kind: 'task_start', task: 't-docs', text: 'Atlas 更新帮助文档与更新日志'},
    {at: 133, kind: 'artifact', artifact: 'a-docs', text: 'Atlas 产出《帮助文档与更新日志》'},
    {at: 134, kind: 'task_done', task: 't-docs', text: '文档已发布'},
    {at: 137, kind: 'mission_done', text: '使命完成：团队版订阅计费已上线'},
  ],
};
