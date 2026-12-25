package freebusylink

import (
	"slices"
	"sort"
	"time"
)

// Interval is the time an event takes up, in any precision.
type Interval struct {
	StartAt time.Time
	EndAt   time.Time
}

type SlotStatus string

const (
	SlotFree SlotStatus = "free"
	SlotBusy SlotStatus = "busy"
)

// Slot is a free or busy part of a day's window, in UTC.
type Slot struct {
	StartAt time.Time
	EndAt   time.Time
	Status  SlotStatus
}

type DaySlots struct {
	Date  LocalDate
	Slots []Slot
}

// CeilMinute is the viewing and issuing time that windows are compared with.
// Rounding up keeps a slot from starting mid-minute, and makes issuance reject
// a link that would show nothing, such as one issued at 17:59:30 for a window
// ending at 18:00 (SPEC-015).
func CeilMinute(t time.Time) time.Time {
	floor := t.Truncate(time.Minute)
	if floor.Equal(t) {
		return t
	}
	return floor.Add(time.Minute)
}

// BuildDaySlots splits each window into free and busy slots by the events,
// keeping only the part from now, rounded up to a minute, onward (SPEC-015).
// A day left with no slot is omitted. The days keep the windows' order,
// which SPEC-015 requires to be ascending by date. The slots never carry
// which events made them busy, so nothing about an event leaves the domain.
func BuildDaySlots(windows []DayWindow, events []Interval, now time.Time) []DaySlots {
	busy := mergeBusy(events)
	from := CeilMinute(now)
	var days []DaySlots
	for _, w := range windows {
		start := w.StartAt
		if start.Before(from) {
			start = from
		}
		if !start.Before(w.EndAt) {
			continue
		}
		days = append(days, DaySlots{Date: w.Date, Slots: split(start.UTC(), w.EndAt.UTC(), busy)})
	}
	return days
}

// mergeBusy widens events to whole minutes and merges the ones that overlap
// or touch, in start order. Widening first lets events less than a minute
// apart merge, since slots are shown in minutes (SPEC-015). Events with no
// length are dropped before widening: they overlap no time, and widening
// would turn them into a busy minute.
func mergeBusy(events []Interval) []Interval {
	widened := make([]Interval, 0, len(events))
	for _, e := range events {
		if !e.StartAt.Before(e.EndAt) {
			continue
		}
		widened = append(widened, Interval{StartAt: e.StartAt.Truncate(time.Minute).UTC(), EndAt: CeilMinute(e.EndAt).UTC()})
	}
	slices.SortFunc(widened, func(a, b Interval) int { return a.StartAt.Compare(b.StartAt) })

	var merged []Interval
	for _, e := range widened {
		if n := len(merged); n > 0 && !e.StartAt.After(merged[n-1].EndAt) {
			if e.EndAt.After(merged[n-1].EndAt) {
				merged[n-1].EndAt = e.EndAt
			}
			continue
		}
		merged = append(merged, e)
	}
	return merged
}

// busy is sorted and merged, so the busy parts never overlap.
func split(start, end time.Time, busy []Interval) []Slot {
	var slots []Slot
	cursor := start
	i := sort.Search(len(busy), func(i int) bool { return busy[i].EndAt.After(start) })
	for ; i < len(busy) && busy[i].StartAt.Before(end); i++ {
		b := busy[i]
		if cursor.Before(b.StartAt) {
			slots = append(slots, Slot{StartAt: cursor, EndAt: b.StartAt, Status: SlotFree})
			cursor = b.StartAt
		}
		bEnd := b.EndAt
		if bEnd.After(end) {
			bEnd = end
		}
		slots = append(slots, Slot{StartAt: cursor, EndAt: bEnd, Status: SlotBusy})
		cursor = bEnd
	}
	if cursor.Before(end) {
		slots = append(slots, Slot{StartAt: cursor, EndAt: end, Status: SlotFree})
	}
	return slots
}
