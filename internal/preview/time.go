package preview

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/davidmolnarnet/firproject/internal/content"
)

type timeInput struct{ Started, Finished, Notes string }

type timeRow struct {
	content.TimeEntry
	Duration  string
	createdAt time.Time
}

type runningTime struct {
	OwnerID, OwnerTitle string
	Entry               content.TimeEntry
	Duration            string
	Seconds             int64
}

type timeData struct {
	Entries []timeRow
	Active  *runningTime
	Total   string
}

func formatTrackedTime(seconds int64) string {
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}

func timeSeconds(entry content.TimeEntry, now time.Time) (int64, error) {
	start, err := time.Parse(time.RFC3339Nano, entry.Started)
	if err != nil {
		return 0, fmt.Errorf("invalid time entry start: %w", err)
	}
	finish := now
	if entry.Finished != "" {
		finish, err = time.Parse(time.RFC3339Nano, entry.Finished)
		if err != nil {
			return 0, fmt.Errorf("invalid time entry finish: %w", err)
		}
	}
	seconds := finish.Unix() - start.Unix()
	if finish.Nanosecond() < start.Nanosecond() {
		seconds--
	}
	return max(0, seconds), nil
}

func buildTimeData(project, selected content.Document, author string, now time.Time) (timeData, error) {
	data := timeData{}
	var total int64
	for _, entry := range selected.TimeEntries {
		seconds, err := timeSeconds(entry, now)
		if err != nil {
			return timeData{}, err
		}
		total += seconds
		created, err := time.Parse(time.RFC3339Nano, entry.Created)
		if err != nil {
			return timeData{}, fmt.Errorf("invalid time entry creation date: %w", err)
		}
		data.Entries = append(data.Entries, timeRow{TimeEntry: entry, Duration: formatTrackedTime(seconds), createdAt: created})
	}
	sort.SliceStable(data.Entries, func(i, j int) bool {
		return data.Entries[i].createdAt.After(data.Entries[j].createdAt)
	})
	data.Total = formatTrackedTime(total)
	if owner, entry, found := content.ActiveTimer(project, author); found {
		seconds, err := timeSeconds(entry, now)
		if err != nil {
			return timeData{}, err
		}
		data.Active = &runningTime{OwnerID: owner.ID, OwnerTitle: owner.Title, Entry: entry, Duration: formatTrackedTime(seconds), Seconds: seconds}
	}
	return data, nil
}

func (current session) author() string {
	if current.userID != "" {
		return current.userID
	}
	return "preview"
}

func parseManualTime(value string) (time.Time, error) {
	if len(value) == 16 {
		value += ":00"
	}
	return time.Parse("2006-01-02T15:04:05", value)
}

func (s *Server) trackTime(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	_, current, ok := s.currentSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid or oversized time form", http.StatusBadRequest)
		return
	}
	if !sameToken(current.csrf, r.PostForm.Get("csrf")) {
		http.Error(w, "Invalid request", http.StatusForbidden)
		return
	}
	id := r.PostForm.Get("id")
	view, month, err := workspaceContext(r.PostForm)
	if err != nil {
		http.Error(w, "Invalid workspace context", http.StatusBadRequest)
		return
	}
	input := timeInput{
		Started: r.PostForm.Get("started"), Finished: r.PostForm.Get("finished"), Notes: r.PostForm.Get("notes"),
	}
	action, now := r.PostForm.Get("action"), time.Now()
	draft := pageData{CSRF: current.csrf, Theme: currentTheme(r), View: view, Month: month, TimeInput: input}
	if action == "manual" {
		draft.DraftKind = "time"
	}
	var start, finish time.Time
	if action == "manual" {
		start, err = parseManualTime(input.Started)
		if err == nil {
			finish, err = parseManualTime(input.Finished)
		}
		if err != nil {
			draft.TimeError = "Enter a valid start and finish in UTC."
			s.projectPage(w, r, id, draft, http.StatusBadRequest)
			return
		}
	}
	s.contentMu.Lock()
	err = s.writeContentLocked(func() error {
		switch action {
		case "start":
			_, err := content.StartTimer(s.root, id, current.author(), input.Notes, now)
			return err
		case "stop":
			return content.StopTimer(s.root, id, r.PostForm.Get("entry"), current.author(), r.PostForm.Get("revision"), now)
		case "manual":
			_, err := content.AddTime(s.root, id, current.author(), input.Notes, start, finish, now)
			return err
		default:
			return fmt.Errorf("%w: invalid time action", content.ErrInvalidItem)
		}
	})
	s.contentMu.Unlock()
	s.backupUncertainMutation(err)
	status := http.StatusBadRequest
	switch {
	case isSafeContentError(err, content.ErrItemNotFound):
		if !s.renderRecoveryDraft(w, id, draft, http.StatusNotFound, "The item was not found.") {
			http.NotFound(w, r)
		}
		return
	case isSafeContentError(err, content.ErrTimeForbidden):
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	case isSafeContentError(err, content.ErrConflict):
		status = http.StatusConflict
	case isSafeContentError(err, content.ErrTimerRunning):
		status = http.StatusConflict
	case isSafeContentError(err, content.ErrInvalidItem):
	case err != nil:
		if draft.DraftKind == "time" {
			s.log.Printf("save tracked time: %v", err)
			s.renderRecoveryDraft(w, id, draft, http.StatusInternalServerError, contentErrorNotice(err, "The save could not be confirmed. Check the server output."))
		} else {
			s.internalError(w, "save tracked time", err)
		}
		return
	default:
		http.Redirect(w, r, workspaceURL(view, id, month)+"#time-tracking", http.StatusSeeOther)
		return
	}
	draft.TimeError = strings.TrimPrefix(err.Error(), content.ErrInvalidItem.Error()+": ")
	s.projectPage(w, r, id, draft, status)
}
