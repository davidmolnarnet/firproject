package preview

import (
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/davidmolnarnet/firproject/internal/content"
)

func TestGanttHierarchyAndDateSemantics(t *testing.T) {
	project := content.Document{Metadata: content.Metadata{Type: "project", Title: "Project"}, Children: []content.Document{
		{Metadata: content.Metadata{Type: "feature", Title: "Feature"}, Children: []content.Document{
			{Metadata: content.Metadata{Type: "task", Title: "Task", PlannedStart: "2028-02-28", PlannedFinish: "2028-03-01"}, Children: []content.Document{
				{Metadata: content.Metadata{Type: "task", Title: "Subtask", PlannedStart: "2028-02-29", PlannedFinish: "2028-02-29"}},
				{Metadata: content.Metadata{Type: "comment", Title: "Skip"}},
			}},
			{Metadata: content.Metadata{Type: "task", Title: "Start only", PlannedStart: "2028-03-01"}},
			{Metadata: content.Metadata{Type: "task", Title: "Finish only", PlannedFinish: "2028-02-28"}},
			{Metadata: content.Metadata{Type: "task", Title: "Unscheduled", Start: "2027-01-01", Due: "2029-01-01"}},
		}},
		{Metadata: content.Metadata{Type: "attachment"}},
	}}
	data, err := buildGantt(project)
	if err != nil || !data.HasDates || data.RangeStart != "2028-02-28" || data.RangeFinish != "2028-03-01" {
		t.Fatalf("Gantt range: %+v %v", data, err)
	}
	if len(data.Rows) != 7 {
		t.Fatalf("unexpected row count: %d", len(data.Rows))
	}
	task, subtask := data.Rows[2], data.Rows[3]
	if task.Path != "Project / Feature" || subtask.Path != "Project / Feature / Task" ||
		math.Abs(task.Width-680) > 0.001 || math.Abs(subtask.Width-680.0/3) > 0.001 {
		t.Fatalf("hierarchy or inclusive leap day span incorrect: %+v %+v", task, subtask)
	}
	if !data.Rows[4].Partial || !data.Rows[5].Partial || data.Rows[6].Scheduled {
		t.Fatal("partial or legacy date semantics incorrect")
	}
	if len(data.Ticks) != 3 || data.Ticks[1].Date != "2028-02-29" {
		t.Fatalf("axis missed leap day: %+v", data.Ticks)
	}
}

func TestGanttSingleDateAndExtremeRange(t *testing.T) {
	for _, tc := range []struct{ start, finish string }{
		{"2028-03-01", "2028-03-01"}, {"0000-01-01", "9999-12-31"}, {"", "2028-03-01"}, {"", ""},
	} {
		project := content.Document{Metadata: content.Metadata{Type: "project", PlannedStart: tc.start, PlannedFinish: tc.finish}}
		data, err := buildGantt(project)
		if err != nil {
			t.Fatal(err)
		}
		row := data.Rows[0]
		if row.Scheduled && (math.IsNaN(row.X) || math.IsInf(row.X, 0) || row.X < 20 || row.X+row.Width > 700) {
			t.Fatalf("bar outside chart: %+v", row)
		}
		if tc.start == "" && tc.finish == "" && data.HasDates {
			t.Fatal("empty schedule invented a range")
		}
		if tc.start == tc.finish && tc.start != "" && (len(data.Ticks) != 1 || row.Width != 680) {
			t.Fatalf("single-day range incorrect: %+v", data)
		}
	}
	for _, meta := range []content.Metadata{
		{Type: "project", PlannedStart: "2027-02-29"},
		{Type: "project", PlannedStart: "2028-03-02", PlannedFinish: "2028-03-01"},
	} {
		if _, err := buildGantt(content.Document{Metadata: meta}); err == nil {
			t.Fatalf("invalid schedule accepted: %+v", meta)
		}
	}
}

func TestGanttRouteAndTheme(t *testing.T) {
	web, _, client, root, _ := testServer(t)
	response, _ := request(t, client, http.MethodGet, web.URL+"/?view=gantt", nil)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("unauthenticated Gantt: %d", response.StatusCode)
	}
	signIn(t, client, web.URL)
	_, empty := request(t, client, http.MethodGet, web.URL+"/?view=gantt", nil)
	if !strings.Contains(empty, "No planned dates yet") || !strings.Contains(empty, "First task") {
		t.Fatal("empty schedule did not preserve hierarchy")
	}
	_, version, err := content.ReadPlanning(root, "first")
	if err != nil {
		t.Fatal(err)
	}
	if err := content.UpdatePlanning(root, "first", version, content.PlanningFields{PlannedStart: "2028-03-01", PlannedFinish: "2028-03-05"}); err != nil {
		t.Fatal(err)
	}
	response, page := request(t, client, http.MethodGet, web.URL+"/?view=gantt", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, `class="gantt-bar type-task"`) ||
		!strings.Contains(page, "2028-03-05") || !strings.Contains(page, `href="/?view=gantt&amp;id=first#item-details"`) ||
		strings.Contains(page, "<img src=x") {
		t.Fatalf("Gantt failed to display escaped project: %d %s", response.StatusCode, page)
	}
	response, _ = request(t, client, http.MethodPost, web.URL+"/theme", url.Values{
		"csrf": {getCSRF(t, page)}, "theme": {"dark"}, "view": {"gantt"},
	})
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/?view=gantt" {
		t.Fatalf("theme lost Gantt view: %d", response.StatusCode)
	}
	response, page = request(t, client, http.MethodGet, web.URL+"/?view=gantt&id=first", nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, "Gantt timeline") || !strings.Contains(page, "Task body") {
		t.Fatalf("Gantt selection did not preserve the view and details: %d", response.StatusCode)
	}
}
