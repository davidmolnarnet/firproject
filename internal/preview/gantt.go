package preview

import (
	"fmt"
	"strings"
	"time"

	"github.com/davidmolnarnet/firproject/internal/content"
)

type ganttData struct {
	Rows        []ganttRow
	Ticks       []ganttTick
	HasDates    bool
	RangeStart  string
	RangeFinish string
}

type ganttRow struct {
	content.Document
	Path      string
	Scheduled bool
	Partial   bool
	X         float64
	Width     float64
}

type ganttTick struct {
	X      float64
	Date   string
	Anchor string
}

// buildGantt consumes validated content; legacy start/due/end never define bars.
func buildGantt(project content.Document) (ganttData, error) {
	var data ganttData
	var visit func(content.Document, []string)
	visit = func(item content.Document, parents []string) {
		if item.Type == "comment" || item.Type == "attachment" {
			return
		}
		data.Rows = append(data.Rows, ganttRow{
			Document: item, Path: strings.Join(parents, " / "),
			Scheduled: item.PlannedStart != "" || item.PlannedFinish != "",
			Partial:   (item.PlannedStart == "") != (item.PlannedFinish == ""),
		})
		path := append(append([]string(nil), parents...), item.Title)
		for _, child := range item.Children {
			visit(child, path)
		}
	}
	visit(project, nil)
	var first, last int64
	day := func(value string) (int64, error) {
		date, err := time.Parse("2006-01-02", value)
		if err != nil {
			return 0, fmt.Errorf("invalid planned date %q: %w", value, err)
		}
		// Unix seconds avoid time.Duration overflow for long date ranges.
		return date.Unix() / 86400, nil
	}
	for _, row := range data.Rows {
		for _, value := range []string{row.PlannedStart, row.PlannedFinish} {
			if value == "" {
				continue
			}
			d, err := day(value)
			if err != nil {
				return ganttData{}, err
			}
			if !data.HasDates {
				first, last, data.HasDates = d, d, true
			} else {
				first, last = min(first, d), max(last, d)
			}
		}
	}
	if !data.HasDates {
		return data, nil
	}
	dateString := func(d int64) string { return time.Unix(d*86400, 0).UTC().Format("2006-01-02") }
	data.RangeStart, data.RangeFinish = dateString(first), dateString(last)
	span := last - first + 1
	scale := 680 / float64(span)
	steps := min(int64(4), last-first)
	for i := int64(0); i <= steps; i++ {
		offset := int64(0)
		if steps > 0 {
			offset = i * (last - first) / steps
		}
		x := 20 + (float64(offset)+0.5)*scale
		anchor := "middle"
		if steps > 0 && i == 0 {
			x, anchor = 20, "start"
		} else if steps > 0 && i == steps {
			x, anchor = 700, "end"
		}
		data.Ticks = append(data.Ticks, ganttTick{X: x, Date: dateString(first + offset), Anchor: anchor})
	}
	for i := range data.Rows {
		row := &data.Rows[i]
		if !row.Scheduled {
			continue
		}
		start, finish := row.PlannedStart, row.PlannedFinish
		if start == "" {
			start = finish
		}
		if finish == "" {
			finish = start
		}
		left, err := day(start)
		if err != nil {
			return ganttData{}, err
		}
		right, err := day(finish)
		if err != nil {
			return ganttData{}, err
		}
		if right < left {
			return ganttData{}, fmt.Errorf("planned finish precedes start for %s", row.ID)
		}
		row.X = 20 + float64(left-first)*scale
		if row.Partial {
			row.X += scale / 2
		} else {
			row.Width = max(3, float64(right-left+1)*scale)
			row.X = min(row.X, 700-row.Width)
		}
	}
	return data, nil
}
