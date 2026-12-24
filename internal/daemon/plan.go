package daemon

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chenhg5/linker/internal/api"
	"github.com/chenhg5/linker/internal/budget"
	"github.com/chenhg5/linker/internal/node"
	"github.com/chenhg5/linker/internal/profile"
)

// The display parser tolerates partial headers. Accounting needs all three
// counters as unambiguous nonnegative integers, including explicit zeros.
func completePlan(h string) bool {
	seen := map[string]bool{}
	for _, part := range strings.Split(h, ";") {
		k, v, _ := strings.Cut(part, "=")
		k = strings.ToLower(strings.TrimSpace(k))
		if k != "total" && k != "download" && k != "upload" {
			continue
		}
		if _, err := strconv.ParseUint(strings.TrimSpace(v), 10, 53); err != nil || seen[k] {
			return false
		}
		seen[k] = true
	}
	return len(seen) == 3
}

func validatePlan(p *profile.Profile, sub profile.Subscription) error {
	if sub.ResetDay < 0 || sub.ResetDay > 31 || sub.ResetDay != 0 && !sub.Metered {
		return errors.New("reset_day requires a metered subscription and a day from 1 to 31")
	}
	if !sub.Metered {
		return nil
	}
	u, err := url.Parse(sub.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return errors.New("a metered plan needs an HTTPS URL")
	}
	if p.TrafficBudget == nil || sub.Name != p.TrafficBudget.Name {
		return errors.New("the plan must match the traffic budget name")
	}
	if sub.Filter != "" || sub.Exclude != "" || len(sub.Rename) > 0 || sub.Flag {
		return errors.New("metered lines use fixed snapshot names")
	}
	return nil
}

// Keep only paid first hops already in the local snapshot. A provider cannot
// add unmetered lines, change the primary or replace local groups and rules.
func (s *Service) preparePlan(sub profile.Subscription, c *subCache) error {
	if err := validatePlan(s.prof, sub); err != nil {
		return err
	}
	b := s.prof.TrafficBudget
	if !c.CompletePlan || c.Usage == nil || c.Usage.Total != b.Limit {
		return errors.New("missing or incompatible subscription usage or plan size")
	}
	if !c.Usage.Expire.IsZero() && !c.Usage.Expire.After(c.UpdatedAt) {
		return errors.New("the subscription has expired")
	}
	byName := map[string]node.Node{}
	for _, n := range c.Nodes {
		byName[n.Name] = n
	}
	var nodes []node.Node
	for _, name := range b.Nodes {
		n, ok := byName[name]
		if !ok {
			return fmt.Errorf("subscription is missing a metered line %q", name)
		}
		nodes = append(nodes, n)
	}
	c.Nodes = nodes
	c.Skipped = nil
	return nil
}

func (s *Service) syncPlan(sub profile.Subscription, c *subCache) error {
	if c == nil || !sub.Metered {
		return nil
	}
	b := s.prof.TrafficBudget
	if b == nil || c.Usage == nil || !c.CompletePlan || c.Usage.Total != b.Limit {
		return errors.New("invalid metered plan")
	}
	return s.budget.Reconcile(min(b.Limit, c.Usage.Upload+c.Usage.Download), c.UpdatedAt, sub.ResetDay, c.Before)
}

func (s *Service) planStatus(st *budget.Status) {
	for _, sub := range s.prof.Subscriptions {
		if !sub.Metered {
			continue
		}
		st.Subscription = sub.Name
		st.Interval = sub.Interval
		st.ResetDay = sub.ResetDay
		c := s.loadSub(sub.Name)
		st.SyncFailed = c.Failures > 0
		if c.Usage != nil && c.CompletePlan {
			used := c.Usage.Upload + c.Usage.Download
			st.ProviderUsed = &used
			st.SyncedAt = c.UpdatedAt.Format(time.RFC3339)
		}
		return
	}
}

// Return an error when a concurrent edit or refresh invalidates this fetch.
func (s *Service) stillCurrent(sub profile.Subscription, c *subCache) bool {
	return slices.ContainsFunc(s.prof.Subscriptions, func(active profile.Subscription) bool {
		return active.Name == sub.Name && active.Metered == sub.Metered && active.URL == sub.URL && active.ResetDay == sub.ResetDay
	}) && (c == nil || !sub.Metered || s.loadSub(sub.Name).UpdatedAt.Before(c.UpdatedAt))
}

func samePlanNodes(a, b *subCache) bool { return reflect.DeepEqual(a.Nodes, b.Nodes) }

// Build without publishing a new cache to disk or reloading the live core.
func (s *Service) checkPlanNodes(sub profile.Subscription, c *subCache, add bool) error {
	p := s.prof.Clone()
	if add {
		p.Subscriptions = append(p.Subscriptions, sub)
	}
	old := s.loadSub(sub.Name)
	s.subs[sub.Name] = c
	defer func() { s.subs[sub.Name] = old }()
	if _, _, _, err := s.build(p); err != nil {
		return errorf(api.CodeInvalid, "", "updated metered nodes cannot be used with the current profile")
	}
	return nil
}

func saveCacheFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".subscription-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func planClient(client *http.Client, sub profile.Subscription) *http.Client {
	if !sub.Metered {
		return client
	}
	copy := *client
	copy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(req, via)
		}
		return nil
	}
	return &copy
}
