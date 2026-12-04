package kernel

import (
	"context"
	"testing"
)

func TestQQOwnerOnly(t *testing.T) {
	b := qqBinding{Owner: "owner"}
	for _, raw := range []string{`{"id":"1","author":{"user_openid":"other"},"content":"run"}`, `{"id":"1","content":"run"}`} {
		if id, _ := b.bossMessage([]byte(raw)); id != "" {
			t.Fatal("unexpected sender")
		}
	}
	if id, _ := b.bossMessage([]byte(`{"id":"m","author":{"user_openid":"owner"},"content":"状态"}`)); id != "m" {
		t.Fatal(id)
	}
}
func TestQQDirectedRelay(t *testing.T) {
	k, s, _, task := prepareR05B5ProductTask(t)
	defer k.Close()
	ctx := context.Background()
	b := qqBinding{Company: s.company, Owner: "boss", App: "1234"}
	_, err := k.pool.Exec(ctx, `INSERT INTO notification_routes(company_id,id,adapter,enabled,destination,status,config)
 VALUES($1,'qq','qq_official',true,'boss','ready','{"appId":"1234","liaison":true,"targetKind":"user"}')`, s.company)
	must(t, err)
	body := "@" + task.Owner + " 请汇报进度"
	_, err = k.pool.Exec(ctx, "INSERT INTO qq_commands(company_id,id,binding,body) VALUES($1,'msg',$2,$3)", s.company, fingerprint(b), body)
	must(t, err)
	for range 2 {
		must(t, k.routeBoss(ctx, b, "msg", body, nil))
	}
	var count int
	must(t, k.pool.QueryRow(ctx, "SELECT count(*) FROM operator_instructions WHERE company_id=$1 AND employee_id=$2 AND content=$3", s.company, task.Owner, body).Scan(&count))
	if count != 1 {
		t.Fatal(count)
	}
}
