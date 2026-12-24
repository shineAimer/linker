package daemon

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chenhg5/linker/internal/api"
	"github.com/chenhg5/linker/internal/budget"
)

func TestPlanBinding(t *testing.T) {
	s := newGroupService(t)
	s.prof.ProxyInterfaces = []string{"test-nic"}
	s.prof.TrafficBudget = &budget.Config{Name: "plan", Nodes: []string{"jp"}, Limit: 1000}
	var step atomic.Int32
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		hdr := "upload=10; download=100; total=1000"
		body := "socks5://10.1.2.3:1080#jp\nsocks5://10.1.2.3:1080#hk\nsocks5://10.1.2.3:1080#unexpected"
		switch step.Load() {
		case 1:
			hdr = "total=1000"
		case 2:
			body = "socks5://10.0.0.1:1080#other"
		case 3:
			hdr = "upload=1; download=1; total=2000"
		case 4:
			hdr = "upload=100; download=900; total=1000"
			body = "socks5://10.1.2.4:1080#jp"
		case 5:
			hdr = "upload=1; download=0; total=1000"
		case 6:
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Subscription-Userinfo", hdr)
		fmt.Fprintln(w, body)
	}))
	defer srv.Close()
	s.http = srv.Client()
	ctx := context.Background()
	q := subReq("plan", srv.URL+"/private?token="+subToken, true)
	q.Metered = true
	q.Interval = "1h"
	q.DryRun = true
	if _, err := s.AddSubscription(ctx, q); err != nil || calls.Load() != 0 {
		t.Fatalf("dry run: %v", err)
	}
	q.DryRun = false
	if _, err := s.AddSubscription(ctx, q); err != nil {
		t.Fatal(err)
	}
	check := func(addr string, remaining int64) {
		t.Helper()
		r, err := s.resolve(s.prof)
		if err != nil {
			t.Fatal(err)
		}
		hk, _ := r.Node("hk")
		jp, _ := r.Node("jp")
		if len(r.Nodes) != 2 || hk.Server != "10.0.0.1" || jp.Server != addr {
			t.Fatal("snapshot scope or node changed")
		}
		if b := s.Status().Budget; b.Remaining != remaining {
			t.Fatalf("remaining %d, want %d", b.Remaining, remaining)
		}
	}
	check("10.1.2.3", 890)
	if info := s.Subscriptions(false)[0]; strings.Contains(info.URL, subToken) || info.Nodes != 1 || !info.Metered {
		t.Fatal("masked subscription")
	}
	s.AutoUpdate(ctx)
	if calls.Load() != 1 {
		t.Fatal("refreshed before due")
	}
	for _, i := range []int32{1, 2, 3, 6} {
		step.Store(i)
		res, err := s.UpdateSubscriptions(ctx, nil)
		if err != nil || len(res) != 1 || res[0].Error == "" || strings.Contains(res[0].Error, subToken) || !s.Status().Budget.SyncFailed {
			t.Fatalf("bad response %d", i)
		}
		check("10.1.2.3", 890)
	}
	step.Store(4)
	c := s.loadSub("plan")
	c.UpdatedAt = time.Now().Add(-2 * time.Hour)
	c.LastAttempt = c.UpdatedAt
	s.AutoUpdate(ctx)
	check("10.1.2.4", 0)
	if b := s.Status().Budget; b.SyncFailed || !b.Blocked || b.ProviderUsed == nil || *b.ProviderUsed != 1000 {
		t.Fatal("auto sync did not recover")
	}
	step.Store(5)
	if _, err := s.UpdateSubscriptions(ctx, nil); err != nil {
		t.Fatal(err)
	}
	check("10.1.2.3", 0)
	day := 12
	if _, err := s.SetSubscription(api.SubscriptionSet{Name: "plan", ResetDay: &day}); err != nil || s.Status().Budget.ResetDay != day {
		t.Fatal("reset day", err)
	}
	if _, err := s.RemoveSubscription(api.NamesRequest{Names: []string{"plan"}}); err != nil {
		t.Fatal(err)
	}
	check("10.0.0.2", 0)
}

func TestPlanStrictHeader(t *testing.T) {
	for _, h := range []string{"total=5", "upload=1; upload=1; download=0; total=5", "upload=-1;download=0;total=5", "upload=NaN;download=0;total=5"} {
		if completePlan(h) {
			t.Fatal(h)
		}
	}
}
