package preview

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/davidmolnarnet/firproject/internal/content"
	"github.com/davidmolnarnet/firproject/internal/identity"
)

func TestTimeTrackingRoutesAndPersistence(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	response, _ := request(t, client, http.MethodPost, web.URL+"/time", nil)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatal("anonymous time tracking allowed")
	}
	signIn(t, client, web.URL)
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	values := url.Values{"csrf": {"bad"}, "id": {"first"}, "action": {"start"}}
	response, _ = request(t, client, http.MethodPost, web.URL+"/time", values)
	if response.StatusCode != http.StatusForbidden {
		t.Fatal("time mutation without CSRF accepted")
	}
	values.Set("csrf", getCSRF(t, page))
	response, _ = request(t, client, http.MethodPost, web.URL+"/time", values)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatal("timer could not start")
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	_, entry, active := content.ActiveTimer(project, "preview")
	if !active {
		t.Fatal("shared-code timer did not use preview identity")
	}
	response, conflict := request(t, client, http.MethodPost, web.URL+"/time", values)
	if response.StatusCode != http.StatusConflict || !strings.Contains(conflict, "already have a running timer") {
		t.Fatal("second timer was not rejected visibly")
	}
	values.Set("action", "stop")
	values.Set("entry", entry.ID)
	values.Set("revision", "stale")
	response, _ = request(t, client, http.MethodPost, web.URL+"/time", values)
	if response.StatusCode != http.StatusConflict {
		t.Fatal("stale timer stop accepted")
	}
	values.Set("revision", entry.Revision)
	response, _ = request(t, client, http.MethodPost, web.URL+"/time", values)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatal("timer could not stop")
	}
	values.Set("action", "manual")
	values.Set("started", "2026-03-01T10:00")
	values.Set("finished", "2026-03-01T11:30:00")
	values.Set("notes", "\nLiteral <script>notes</script>")
	response, _ = request(t, client, http.MethodPost, web.URL+"/time", values)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatal("manual time could not be saved")
	}
	_, page = request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	if strings.Contains(page, "<script>notes</script>") || !strings.Contains(page, "Literal &lt;script&gt;notes") ||
		!strings.Contains(page, "manual · 01:30:00") {
		t.Fatal("recorded time was not displayed correctly and safely")
	}
	values.Set("started", "invalid")
	response, page = request(t, client, http.MethodPost, web.URL+"/time", values)
	if response.StatusCode != http.StatusBadRequest ||
		!strings.Contains(page, "<textarea id=\"time-notes\" name=\"notes\" rows=\"2\" maxlength=\"1000\">\n\nLiteral &lt;script&gt;notes") ||
		!strings.Contains(page, `class="manual-time" open`) {
		t.Fatal("invalid manual entry lost its retained draft")
	}
}

func TestTimeTrackingUsesAccountPermissions(t *testing.T) {
	web, _, client, root, _, _, password := accountServer(t, context.Background(), func(config *identity.Config) {
		other := config.Users[0]
		other.ID = "other-editor"
		config.Users = append(config.Users, other)
	})
	accountSignIn(t, client, web.URL, "test-editor", password)
	_, page := request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	response, _ := request(t, client, http.MethodPost, web.URL+"/time", url.Values{
		"csrf": {getCSRF(t, page)}, "id": {"first"}, "action": {"start"}, "author": {"forged-author"},
	})
	if response.StatusCode != http.StatusSeeOther {
		t.Fatal("editor could not start timer")
	}
	project, err := content.LoadProject(root)
	if err != nil {
		t.Fatal(err)
	}
	_, entry, found := content.ActiveTimer(project, "test-editor")
	if !found {
		t.Fatal("timer did not use authenticated account")
	}
	accountSignIn(t, client, web.URL, "other-editor", password)
	_, page = request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	response, _ = request(t, client, http.MethodPost, web.URL+"/time", url.Values{
		"csrf": {getCSRF(t, page)}, "id": {"first"}, "action": {"stop"},
		"entry": {entry.ID}, "revision": {entry.Revision},
	})
	if response.StatusCode != http.StatusForbidden {
		t.Fatal("another editor stopped an account's timer")
	}
	accountSignIn(t, client, web.URL, "test-viewer", password)
	_, page = request(t, client, http.MethodGet, web.URL+"/?id=first", nil)
	response, _ = request(t, client, http.MethodPost, web.URL+"/time", url.Values{
		"csrf": {getCSRF(t, page)}, "id": {"first"}, "action": {"start"},
	})
	if response.StatusCode != http.StatusForbidden || strings.Contains(page, `action="/time"`) {
		t.Fatal("viewer could modify tracked time")
	}
}

func TestTrackedTimeDurationPrecisionAndLongRanges(t *testing.T) {
	entry := content.TimeEntry{
		Started: "2026-03-01T10:00:00.9Z", Finished: "2026-03-01T10:00:01.1Z",
	}
	if seconds, err := timeSeconds(entry, time.Now()); err != nil || seconds != 0 {
		t.Fatal("subsecond timer incorrectly rounded up")
	}
	entry.Started, entry.Finished = "0000-01-01T00:00:00Z", "9999-12-31T23:59:59Z"
	if seconds, err := timeSeconds(entry, time.Now()); err != nil || seconds < 300000000000 {
		t.Fatal("long time range overflowed")
	}
}
