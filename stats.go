package main

import (
	"errors"
	"fmt"
	"strings"
)

type tally struct {
	Name  *string
	Count int64
}

type stats struct {
	Columns []struct {
		Name                   string
		Received, Sent, Failed int64
	}
	Received, Sent, Delivered, Failed, OnTheWay, Parts int64
	ByKey, Failures                                    []tally
	BySim                                              []struct {
		Slot           *int
		Received, Sent int64
	}
	RetentionDays int
}

var spans = map[string]string{"day": "The last 24 hours", "week": "The last 7 days", "month": "The last 30 days"}

func (a *app) stats([]string) error {
	if spans[a.span] == "" {
		return errors.New("--range has to be day, week or month")
	}
	var s stats
	answer, err := a.client.call("GET", "stats?range="+a.span, nil, &s)
	if err != nil || a.raw(answer) {
		return err
	}
	fmt.Fprintf(a.out, "%s\n\n", spans[a.span])
	table := a.table()
	fmt.Fprintf(table, "received\t%s\nsent\t%s\n  delivered\t%s\n  on the way\t%s\nfailed\t%s\n", count(s.Received), count(s.Sent), count(s.Delivered), count(s.OnTheWay), count(s.Failed))
	if s.Parts != s.Sent {
		fmt.Fprintf(table, "carriers count\t%s, because long texts are sent in parts\n", count(s.Parts))
	}
	if err := table.Flush(); err != nil {
		return err
	}

	busy := false
	table = a.table()
	fmt.Fprintln(table, "\nWHEN\tRECEIVED\tSENT\tFAILED")
	for _, column := range s.Columns {
		if column.Received+column.Sent+column.Failed > 0 {
			busy = true
			fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", cell(column.Name), count(column.Received), count(column.Sent), count(column.Failed))
		}
	}
	if busy {
		if err := table.Flush(); err != nil {
			return err
		}
	}
	if len(s.BySim) > 1 {
		table = a.table()
		fmt.Fprintln(table, "\nSIM\tRECEIVED\tSENT")
		for _, sim := range s.BySim {
			name := "unknown"
			if sim.Slot != nil {
				name = fmt.Sprint(*sim.Slot + 1)
			}
			fmt.Fprintf(table, "%s\t%s\t%s\n", name, count(sim.Received), count(sim.Sent))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}
	for _, list := range []struct {
		title, unnamed string
		entries        []tally
	}{{"SENT BY", "unknown", s.ByKey}, {"WHY TEXTS FAILED", "unknown", s.Failures}} {
		if len(list.entries) == 0 {
			continue
		}
		table = a.table()
		fmt.Fprintf(table, "\n%s\t\n", list.title)
		for _, entry := range list.entries {
			fmt.Fprintf(table, "%s\t%s\n", cell(or(entry.Name, list.unnamed)), count(entry.Count))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}
	if days := map[string]int{"day": 1, "week": 7, "month": 30}[a.span]; s.RetentionDays > 0 && s.RetentionDays < days {
		fmt.Fprintf(a.out, "\nMessages are kept for %d days, so nothing is older.\n", s.RetentionDays)
	}
	return nil
}

// Numbers as people read them.

func short(value float64) string {
	if value < 99.95 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", value), ".0")
	}
	return fmt.Sprintf("%.0f", value)
}

func count(value int64) string {
	switch {
	case value < 1000:
		return fmt.Sprint(value)
	case value < 1_000_000:
		return fmt.Sprintf("%d,%03d", value/1000, value%1000)
	default:
		return short(float64(value)/1e6) + "M"
	}
}

func size(value *int64) string {
	switch {
	case value == nil:
		return "-"
	case *value < 1000:
		return fmt.Sprintf("%d B", *value)
	case *value < 1_000_000:
		return short(float64(*value)/1e3) + " kB"
	case *value < 1_000_000_000:
		return short(float64(*value)/1e6) + " MB"
	default:
		return short(float64(*value)/1e9) + " GB"
	}
}

func percent(value *float64) string {
	switch {
	case value == nil:
		return "-"
	case *value > 0 && *value < 0.1:
		return "<0.1%"
	default:
		return short(*value) + "%"
	}
}
