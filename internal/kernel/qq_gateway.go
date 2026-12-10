package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
)

// QQRouter classifies a boss message for the given company.
type QQRouter func(ctx context.Context, companyID, input string) (string, string, error)
type qqBinding struct {
	Company, App, Owner string
	Sandbox             bool
}
type qqResume struct {
	session string
	seq     int
}

const qqEnabled = ` FROM notification_routes r JOIN companies c ON c.id=r.company_id
 WHERE c.state='active' AND r.enabled AND r.adapter='qq_official' AND r.config->>'liaison'='true'
 AND r.config->>'targetKind'='user' AND r.destination<>''
 AND NOT EXISTS(SELECT 1 FROM notification_routes x WHERE x.company_id<>r.company_id AND x.adapter='qq_official'
 AND x.enabled AND x.config->>'liaison'='true' AND x.config->>'appId'=r.config->>'appId')`

func (k *Kernel) RunQQLiaisons(ctx context.Context, route QQRouter) {
	running := map[qqBinding]context.CancelFunc{}
	var wg sync.WaitGroup
	defer func() {
		for _, cancel := range running {
			cancel()
		}
		wg.Wait()
	}()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		rows, err := k.pool.Query(ctx, `SELECT r.company_id,r.config->>'appId',r.destination,COALESCE((r.config->>'sandbox')::boolean,false)`+qqEnabled)
		if err != nil {
			continue
		}
		all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[qqBinding])
		if err != nil {
			continue
		}
		keep := map[qqBinding]bool{}
		for _, b := range all {
			keep[b] = true
			if running[b] != nil {
				continue
			}
			c, cancel := context.WithCancel(ctx)
			running[b] = cancel
			wg.Go(func() {
				var resume qqResume
				for c.Err() == nil {
					err := k.listenQQ(c, b, &resume)
					if c.Err() != nil {
						return
					}
					if err != nil {
						k.qqStatus(c, b, "连接中断，正在重试")
					}
					select {
					case <-c.Done():
						return
					case <-time.After(12 * time.Second):
					}
				}
			})
			wg.Go(func() { k.relayQQ(c, b, route) })
		}
		for b, cancel := range running {
			if !keep[b] {
				cancel()
				delete(running, b)
			}
		}
	}
}
func (k *Kernel) qqStatus(ctx context.Context, b qqBinding, status string) {
	_, _ = k.pool.Exec(ctx, "UPDATE notification_routes SET liaison_state=$2 WHERE company_id=$1 AND adapter='qq_official' AND destination=$3", b.Company, status, b.Owner)
}
func (k *Kernel) listenQQ(ctx context.Context, b qqBinding, resume *qqResume) error {
	secret, err := k.ReadNotificationSecret(b.Company, "qq_official")
	if err != nil {
		return err
	}
	token, err := getQQAccessToken(ctx, b.App, secret)
	if err != nil {
		return err
	}
	base := "https://api.sgroup.qq.com"
	if b.Sandbox {
		base = "https://sandbox.api.sgroup.qq.com"
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/gateway", nil)
	req.Header.Set("Authorization", "QQBot "+token)
	client := http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	var gateway struct{ URL string }
	err = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&gateway)
	resp.Body.Close()
	u, e := url.Parse(gateway.URL)
	if err != nil || e != nil || u.Scheme != "wss" || !strings.HasSuffix(u.Hostname(), ".qq.com") {
		return errors.New("QQ gateway unavailable")
	}
	ws, _, err := websocket.DefaultDialer.DialContext(ctx, u.String(), nil)
	if err != nil {
		return err
	}
	defer ws.Close()
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	ws.SetReadLimit(1 << 20)
	type frame struct {
		Op int
		S  int
		T  string
		D  json.RawMessage
	}
	next := make(chan frame, 8)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(next)
		for {
			var f frame
			if ws.ReadJSON(&f) != nil {
				return
			}
			select {
			case next <- f:
			case <-done:
				return
			}
		}
	}()
	send := func(op int, d any) error {
		ws.SetWriteDeadline(time.Now().Add(8 * time.Second))
		return ws.WriteJSON(map[string]any{"op": op, "d": d})
	}
	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()
	waiting := false
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-heartbeat.C:
			if waiting {
				return errors.New("QQ heartbeat expired")
			}
			waiting = true
			if err = send(1, resume.seq); err != nil {
				return err
			}
		case f, ok := <-next:
			if !ok {
				return io.EOF
			}
			switch f.Op {
			case 10:
				var hello struct {
					Interval int `json:"heartbeat_interval"`
				}
				if json.Unmarshal(f.D, &hello) != nil || hello.Interval < 1000 {
					return errors.New("invalid QQ hello")
				}
				heartbeat.Reset(time.Duration(hello.Interval) * time.Millisecond)
				auth := map[string]any{"token": "QQBot " + token}
				if resume.session == "" {
					auth["intents"] = 1 << 25
					auth["shard"] = []int{0, 1}
					err = send(2, auth)
				} else {
					auth["session_id"] = resume.session
					auth["seq"] = resume.seq
					err = send(6, auth)
				}
				if err != nil {
					return err
				}
			case 11:
				waiting = false
			case 1:
				if err = send(1, resume.seq); err != nil {
					return err
				}
			case 7:
				return io.EOF
			case 9:
				*resume = qqResume{}
				return io.EOF
			case 0:
				switch f.T {
				case "READY", "RESUMED":
					if f.T == "READY" {
						var d struct {
							Session string `json:"session_id"`
						}
						_ = json.Unmarshal(f.D, &d)
						resume.session = d.Session
					}
					k.qqStatus(ctx, b, "已连接")
				case "C2C_MESSAGE_CREATE":
					id, body := b.bossMessage(f.D)
					if id != "" {
						_, err = k.pool.Exec(ctx, `INSERT INTO qq_commands(company_id,id,binding,body) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, b.Company, id, fingerprint(b), body)
						if err != nil {
							return err
						}
					}
				}
				resume.seq = f.S
			}
		}
	}
}

func (b qqBinding) bossMessage(raw []byte) (string, string) {
	var d struct {
		ID, Content string
		Author      struct {
			OpenID string `json:"user_openid"`
		}
	}
	if json.Unmarshal(raw, &d) != nil || b.Owner == "" || d.Author.OpenID != b.Owner || len(d.ID) > 512 || strings.TrimSpace(d.Content) == "" {
		return "", ""
	}
	return d.ID, strings.TrimSpace(d.Content)
}
