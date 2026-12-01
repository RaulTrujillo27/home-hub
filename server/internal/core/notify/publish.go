package notify

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// payload is what the service worker receives (encrypted end to end).
type payload struct {
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	URL   string `json:"url"`
	Tag   string `json:"tag,omitempty"`
}

// maxActors caps the actors kept per grouped delivery.
const maxActors = 20

// Publish queues n for each recipient that is a member of n.Household,
// except the actor, as one delivery per recipient (idempotent by type and
// key). When the module is disabled in the household or the person turned
// the type off, the delivery is recorded as skipped. Grouped notices
// (n.Group) accumulate in the recipient's pending delivery instead.
//
// Pass the transaction app when called inside one: the deliveries are part
// of it. With push disabled on this server, Publish validates n and does
// nothing else.
func Publish(app core.App, n Notice) error {
	r := rt(app)
	t, ok := r.typ(n.Type)
	if !ok {
		return fmt.Errorf("notify: unknown type %q", n.Type)
	}
	if err := validateNotice(n, t); err != nil {
		return err
	}
	if r.currentSender() == nil {
		return nil
	}
	now := r.clock()
	notBefore := n.NotBefore.UTC()
	if notBefore.Before(now) {
		notBefore = now
	}
	expires := n.ExpiresAt.UTC()
	if expires.IsZero() {
		expires = now.Add(defaultTTL)
	}
	if !expires.After(now) {
		return nil
	}
	recipients, err := members(app, n.Household, n.Recipients, n.Actor)
	if err != nil || len(recipients) == 0 {
		return err
	}
	moduleOn, err := moduleEnabled(app, n.Household, t.Module)
	if err != nil {
		return err
	}
	d := delivery{
		household: n.Household, typ: n.Type, key: n.Key, group: n.Group, urgency: string(n.Urgency), topic: n.Topic,
		notBefore: notBefore, expires: expires, now: now,
	}
	err = app.RunInTransaction(func(tx core.App) error {
		for _, user := range recipients {
			on := moduleOn
			if on {
				if on, err = preferenceEnabled(tx, user, t); err != nil {
					return err
				}
			}
			d.user = user
			if n.Group != "" {
				if !on {
					continue
				}
				if err := accumulate(tx, t, n, d); err != nil {
					return err
				}
				continue
			}
			p, err := buildPayload(n.Title, n.Body, n.URL, n.Tag)
			if err != nil {
				return err
			}
			d.payload, d.status, d.count = p, StatusPending, 0
			if !on {
				d.status = StatusSkipped
			}
			if err := insertDelivery(tx, d); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	r.signal()
	return nil
}

func validateNotice(n Notice, t Type) error {
	if n.Household == "" {
		return fmt.Errorf("notify: notice %q without household", n.Type)
	}
	if n.Group == "" {
		if n.Key == "" || len(n.Key) > maxKey {
			return fmt.Errorf("notify: notice %q needs a key of up to %d bytes", n.Type, maxKey)
		}
		if strings.TrimSpace(n.Title) == "" {
			return fmt.Errorf("notify: notice %q without title", n.Type)
		}
	} else {
		if t.Format == nil {
			return fmt.Errorf("notify: type %q has no Format for grouped notices", n.Type)
		}
		if len(n.Group) > maxGroup {
			return fmt.Errorf("notify: group of %q too long", n.Type)
		}
		if n.Count < 0 {
			return fmt.Errorf("notify: negative count in %q", n.Type)
		}
	}
	if !validAppURL(n.URL) {
		return fmt.Errorf("notify: notice %q needs an app-relative url", n.Type)
	}
	if n.Topic != "" && !topicRe.MatchString(n.Topic) {
		return fmt.Errorf("notify: invalid topic in %q", n.Type)
	}
	switch n.Urgency {
	case "", UrgencyVeryLow, UrgencyLow, UrgencyNormal, UrgencyHigh:
	default:
		return fmt.Errorf("notify: invalid urgency in %q", n.Type)
	}
	if n.Group == "" {
		if _, err := buildPayload(n.Title, n.Body, n.URL, n.Tag); err != nil {
			return err
		}
	}
	return nil
}

// validAppURL: a path of this app ("/…"), never another origin ("//host",
// "/\host", "https://…").
func validAppURL(u string) bool {
	return strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") && !strings.ContainsAny(u, "\\") &&
		len(u) <= maxURL && strings.IndexFunc(u, unicode.IsControl) < 0
}

func buildPayload(title, body, url, tag string) (string, error) {
	b, err := json.Marshal(payload{Title: clip(title, maxTitle), Body: clip(body, maxBody), URL: url, Tag: clip(tag, 64)})
	if err != nil {
		return "", err
	}
	if len(b) > maxPayload {
		return "", fmt.Errorf("notify: payload of %d bytes (max %d)", len(b), maxPayload)
	}
	return string(b), nil
}

// clip trims spaces, replaces control characters and cuts to max runes.
func clip(s string, max int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}
	return s
}

// members returns the ids (deduplicated, in order, without "" and actor)
// that are members of household.
func members(app core.App, household string, ids []string, actor string) ([]string, error) {
	var want []any
	for _, id := range ids {
		if id != "" && id != actor && !slices.Contains(want, any(id)) {
			want = append(want, id)
		}
	}
	if len(want) == 0 {
		return nil, nil
	}
	var found []string
	err := app.DB().Select("user").From("memberships").
		Where(dbx.HashExp{"household": household}).AndWhere(dbx.In("user", want...)).Column(&found)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(found))
	for _, id := range want {
		if slices.Contains(found, id.(string)) {
			out = append(out, id.(string))
		}
	}
	return out, nil
}

func isMember(app core.App, household, user string) (bool, error) {
	got, err := members(app, household, []string{user}, "")
	return len(got) == 1, err
}

func moduleEnabled(app core.App, household, module string) (bool, error) {
	var n int
	err := app.DB().Select("count(*)").From("household_modules").
		Where(dbx.HashExp{"household": household, "module_id": module, "enabled": true}).Row(&n)
	return n > 0, err
}

// HouseholdsWithModule returns the ids of the households where module is
// enabled, sorted. Module schedulers iterate over them.
func HouseholdsWithModule(app core.App, module string) ([]string, error) {
	var ids []string
	err := app.DB().Select("household").From("household_modules").
		Where(dbx.HashExp{"module_id": module, "enabled": true}).OrderBy("household").Column(&ids)
	return ids, err
}

// preferenceEnabled is the person's choice for t, or t.Default.
func preferenceEnabled(app core.App, user string, t Type) (bool, error) {
	r, err := app.FindFirstRecordByFilter(colPreferences, "user = {:u} && type = {:t}", dbx.Params{"u": user, "t": t.ID})
	if errors.Is(err, sql.ErrNoRows) {
		return t.Default, nil
	}
	if err != nil {
		return false, err
	}
	return r.GetBool("enabled"), nil
}

// delivery is a push_deliveries row to insert.
type delivery struct {
	user, household, typ, key, group, urgency, topic, payload, status string
	count                                                             int
	actors                                                            []string
	notBefore, expires, now                                           time.Time
}

func dbTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(types.DefaultDateLayout)
}

// insertDelivery inserts d unless a delivery with the same user, type and key
// (or a pending one of the same group) exists: INSERT … ON CONFLICT DO
// NOTHING on the unique indexes, so publishing twice never duplicates.
func insertDelivery(app core.App, d delivery) error {
	actors, err := json.Marshal(d.actors)
	if err != nil {
		return err
	}
	if d.actors == nil {
		actors = []byte("[]")
	}
	now := dbTime(d.now)
	_, err = app.NonconcurrentDB().NewQuery(`INSERT INTO {{` + colDeliveries + `}}
		([[id]], [[user]], [[household]], [[type]], [[key]], [[payload]], [[group]], [[count]], [[actors]], [[urgency]], [[topic]],
		 [[not_before]], [[expires_at]], [[status]], [[attempts]], [[sent_at]], [[created]], [[updated]])
		VALUES ({:id}, {:user}, {:household}, {:type}, {:key}, {:payload}, {:group}, {:count}, {:actors}, {:urgency}, {:topic},
		 {:notBefore}, {:expires}, {:status}, 0, '', {:now}, {:now})
		ON CONFLICT DO NOTHING`).Bind(dbx.Params{
		"id": core.GenerateDefaultRandomId(), "user": d.user, "household": d.household, "type": d.typ, "key": d.key,
		"payload": d.payload, "group": d.group, "count": d.count, "actors": string(actors), "urgency": d.urgency, "topic": d.topic,
		"notBefore": dbTime(d.notBefore), "expires": dbTime(d.expires), "status": d.status, "now": now,
	}).Execute()
	return err
}

// accumulate adds n to the recipient's pending delivery of the household's group (or
// starts one). It is sent after a calm period since the last change and no
// sooner than groupCap after the last one sent of the group.
func accumulate(tx core.App, t Type, n Notice, d delivery) error {
	// Per household too: the same Group string in two households never merges.
	row, err := tx.FindFirstRecordByFilter(colDeliveries, "user = {:u} && household = {:h} && type = {:t} && group = {:g} && status = {:s}",
		dbx.Params{"u": d.user, "h": n.Household, "t": t.ID, "g": n.Group, "s": StatusPending})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var lastSent string
	err = tx.DB().NewQuery(`SELECT COALESCE(MAX([[sent_at]]), '') FROM {{` + colDeliveries + `}}
		WHERE [[user]] = {:u} AND [[household]] = {:h} AND [[type]] = {:t} AND [[group]] = {:g} AND [[status]] = {:s}`).
		Bind(dbx.Params{"u": d.user, "h": n.Household, "t": t.ID, "g": n.Group, "s": StatusSent}).Row(&lastSent)
	if err != nil {
		return err
	}
	notBefore := d.now.Add(groupCalm)
	if d.notBefore.After(notBefore) {
		notBefore = d.notBefore
	}
	if lastSent != "" {
		last, err := types.ParseDateTime(lastSent)
		if err != nil {
			return err
		}
		if c := last.Time().Add(groupCap); c.After(notBefore) {
			notBefore = c
		}
	}

	count := max(n.Count, 1)
	var actors []string
	if row != nil {
		count += row.GetInt("count")
		if err := json.Unmarshal([]byte(row.GetString("actors")), &actors); err != nil {
			return fmt.Errorf("notify: actors of delivery %s: %w", row.Id, err)
		}
	}
	if n.Actor != "" && !slices.Contains(actors, n.Actor) && len(actors) < maxActors {
		actors = append(actors, n.Actor)
	}
	title, body, err := t.Format(tx, GroupState{Household: n.Household, Count: count, Actors: slices.Clone(actors)})
	if err != nil {
		return err
	}
	p, err := buildPayload(title, body, n.URL, n.Tag)
	if err != nil {
		return err
	}
	if row == nil {
		d.key = "group:" + core.GenerateDefaultRandomId()
		d.payload, d.status, d.count, d.actors, d.notBefore = p, StatusPending, count, actors, notBefore
		return insertDelivery(tx, d)
	}
	row.Set("count", count)
	row.Set("actors", actors)
	row.Set("payload", types.JSONRaw(p))
	row.Set("not_before", dbTime(notBefore))
	row.Set("expires_at", dbTime(d.expires))
	row.Set("urgency", d.urgency)
	row.Set("topic", d.topic)
	return tx.Save(row)
}
