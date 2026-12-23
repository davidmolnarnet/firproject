package preview

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/davidmolnarnet/firproject/internal/content"
)

func TestCalendarDatesAndHierarchy(t *testing.T) {
	project := content.Document{Metadata: content.Metadata{Type: "project", Title: "Project"}, Children: []content.Document{
		{Metadata: content.Metadata{Type: "feature", Title: "Feature"}, Children: []content.Document{
			{Metadata: content.Metadata{Type: "task", ID: "parent", Title: "Parent", PlannedStart: "2028-02-28", PlannedFinish: "2028-03-01"}, Children: []content.Document{
				{Metadata: content.Metadata{Type: "task", ID: "nested", Title: "Nested", Due: "2028-02-29"}},
				{Metadata: content.Metadata{Type: "comment", ID: "skip", Due: "2028-02-29"}},
			}},
			{Metadata: content.Metadata{Type: "task", ID: "partial", PlannedFinish: "2028-02-28"}},
			{Metadata: content.Metadata{Type: "task", ID: "legacy", Start: "2028-02-29"}},
		}},
		{Metadata: content.Metadata{Type: "milestone", ID: "milestone", Due: "2028-02-29"}},
		{Metadata: content.Metadata{Type: "event", ID: "event", Start: "2028-02-29T00:30:00+02:00", End: "2028-03-01T02:00:00+02:00"}},
	}}
	data, err := buildCalendar(project, "2028-02", time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	days := make(map[int]calendarDay)
	for _, week := range data.Weeks {
		if len(week) != 7 {
			t.Fatal("incomplete calendar week")
		}
		for _, day := range week {
			if day.Number != 0 {
				days[day.Number] = day
			}
			for _, entry := range day.Entries {
				if entry.ID == "legacy" || entry.ID == "skip" {
					t.Fatal("legacy dates or comments leaked into calendar")
				}
			}
		}
	}
	if len(days) != 29 || len(days[28].Entries) != 3 || len(days[29].Entries) != 4 || !days[29].Today {
		t.Fatalf("leap day or partial schedule incorrect: %+v", days[29])
	}
	nested := days[29].Entries[1]
	if nested.ID != "nested" || nested.Path != "Project / Feature / Parent" || nested.Kind != "deadline" {
		t.Fatalf("nested deadline lost hierarchy: %+v", nested)
	}
	event := days[28].Entries[2]
	if event.Kind != "event" || !strings.Contains(event.Detail, "2028-02-28 22:30:00") {
		t.Fatalf("event not converted to UTC: %+v", event)
	}
	march, err := buildCalendar(project, "2028-03", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, week := range march.Weeks {
		for _, day := range week {
			if day.Number == 1 && (len(day.Entries) != 1 || day.Entries[0].ID != "parent") {
				t.Fatal("event incorrectly included its exclusive midnight end")
			}
		}
	}
}

func TestCalendarBoundariesAndInput(t *testing.T) {
	for _, month := range []string{"0000-01", "9999-12", "2026-02", ""} {
		data, err := buildCalendar(content.Document{}, month, time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		if data.Entries != 0 || len(data.Weeks) < 4 || len(data.Weeks) > 6 {
			t.Fatalf("invalid calendar shape: %+v", data)
		}
		if month == "0000-01" && data.Previous != "" || month == "9999-12" && data.Next != "" {
			t.Fatal("month navigation exceeded supported year range")
		}
		if month == "" && data.Month != "2026-12" {
			t.Fatal("default month ignored injected UTC clock")
		}
	}
	for _, month := range []string{"2026-13", "2026-1", "2026-00", "10000-01", "<script>"} {
		if _, err := buildCalendar(content.Document{}, month, time.Now()); err == nil {
			t.Fatalf("invalid month accepted: %s", month)
		}
	}
	for _, meta := range []content.Metadata{
		{PlannedStart: "invalid"}, {PlannedStart: "2028-03-02", PlannedFinish: "2028-03-01"},
		{Due: "2027-02-29"}, {Type: "event", Start: "invalid", End: "invalid"},
	} {
		if _, err := buildCalendar(content.Document{Metadata: meta}, "2028-03", time.Now()); err == nil {
			t.Fatalf("invalid calendar content accepted: %+v", meta)
		}
	}
}

func TestCalendarRouteAndTheme(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	response, _ := request(t, client, http.MethodGet, web.URL+"/?view=calendar", nil)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatal("unauthenticated calendar exposed")
	}
	signIn(t, client, web.URL)
	_, version, err := content.ReadPlanning(root, "first")
	if err != nil {
		t.Fatal(err)
	}
	if err := content.UpdatePlanning(root, "first", version, content.PlanningFields{PlannedStart: "2028-02-29"}); err != nil {
		t.Fatal(err)
	}
	response, page := request(t, client, http.MethodGet, web.URL+"/?view=calendar&month=2028-02", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, "February 2028") ||
		!strings.Contains(page, "First task") || strings.Contains(page, "<img src=x") ||
		!strings.Contains(page, `href="/?view=calendar&amp;month=2028-02&amp;id=first#item-details"`) {
		t.Fatalf("calendar route failed: %d %s", response.StatusCode, page)
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/theme", url.Values{
		"csrf": {getCSRF(t, page)}, "theme": {"dark"}, "view": {"calendar"}, "month": {"2028-02"},
	})
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?view=calendar&month=2028-02" {
		t.Fatal("theme change lost calendar month")
	}
	response, _ = request(t, client, http.MethodGet, web.URL+"/?view=calendar&month=invalid", nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatal("invalid month was not reported")
	}
	response, page = request(t, client, http.MethodGet, web.URL+"/?view=calendar&month=2028-02&id=first", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, "February 2028") ||
		!strings.Contains(page, "Task body") || !strings.Contains(page, `href="/?view=calendar&amp;month=2028-03&amp;id=first"`) {
		t.Fatal("calendar selection did not preserve the month and details")
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/theme", url.Values{
		"csrf": {getCSRF(t, page)}, "theme": {"dark"}, "view": {"calendar"}, "month": {"2028-02"}, "id": {"first"},
	})
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?view=calendar&month=2028-02&id=first" {
		t.Fatal("theme change lost calendar selection")
	}
}
