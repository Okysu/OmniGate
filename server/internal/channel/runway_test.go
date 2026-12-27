package channel

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/identity"
	"omnigate/internal/platform/db/dbtest"
)

func TestRunwayHours(t *testing.T) {
	now := time.Now().UTC()
	history := []balanceSample{
		{now.Add(-4 * time.Hour), "USD", 2000, true},
		{now.Add(-3 * time.Hour), "CNY", 100, true},
		{now.Add(-150 * time.Minute), "CNY", 95, true},
		{now.Add(-2 * time.Hour), "CNY", 100, true},
		{now.Add(-time.Hour), "CNY", 90, true},
		{now, "CNY", 85, true},
	}
	if got := runwayHours(history, now); got == nil || *got != 7.65 {
		t.Fatalf("peak and reserve: %v", got)
	}
	if runwayHours(history, now.Add(3*time.Hour)) != nil || runwayHours(history[1:3], now.Add(-150*time.Minute)) != nil {
		t.Fatal("estimated stale or short interval")
	}
	if runwayHours(history[:2], history[1].at) != nil {
		t.Fatal("combined currencies")
	}
	if runwayHours([]balanceSample{history[1], history[3]}, history[3].at) != nil {
		t.Fatal("estimated with no movement")
	}
}

func TestWeeklyFlexSupply(t *testing.T) {
	q := dbtest.Open(t)
	ctx := context.Background()
	owner, id, plugin, version := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := q.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO users(id,display_name,role) VALUES($1,'op',$2)", owner, identity.RoleSystemAdmin)
	exec("INSERT INTO plugins(id,plugin_key,name,source) VALUES($1,'sample','sample','upload')", plugin)
	exec("INSERT INTO plugin_versions(id,plugin_id,version,manifest,content_hash,approval) VALUES($1,$2,'1.0.0','{}','sample','approved')", version, plugin)
	exec(`INSERT INTO channels(id,owner_id,name,type,base_url,scope,plugin_version_id,alert_balance_below)
		VALUES($1,$2,'up','openai','https://x.test','global',$3,'5')`, id, owner, version)
	exec("INSERT INTO channel_models(channel_id,model,upstream_model) VALUES($1,'astra','a')", id)
	now := time.Now().UTC().Truncate(time.Hour)
	check := func(model string, want bool) {
		t.Helper()
		ok, err := WeeklyFlexSupply(ctx, q, []string{model}, now)
		if err != nil || ok != want {
			t.Fatalf("supply %s %t: %v", model, ok, err)
		}
	}
	sample := func(at time.Time, balance string) {
		t.Helper()
		if err := saveBalanceSample(ctx, q, version, BalanceReading{ChannelID: id, FetchedAt: at, Total: balance, Currency: "USD", Available: true}); err != nil {
			t.Fatal(err)
		}
	}
	check("other", true)
	check("astra", false)
	sample(now.Add(-time.Hour), "70")
	sample(now, "60")
	check("astra", false) // 5.4 safe hours even though the fixed threshold is 5
	now = now.Add(time.Minute)
	sample(now, "200")
	sample(now.Add(-time.Second), "1") // older result cannot replace a newer reading
	check("astra", true)
	now = now.Add(3 * time.Hour)
	check("astra", false)
	sample(now, "3")
	check("astra", false)
	exec("UPDATE channels SET scope='private' WHERE id=$1", id)
	check("astra", true)
	exec("UPDATE channels SET scope='global',alert_balance_below=NULL WHERE id=$1", id)
	check("astra", true)
}
