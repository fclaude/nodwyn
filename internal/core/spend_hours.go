package core

import (
	"errors"
	"maps"
	"slices"
	"time"
)

// SpendHour is what the requests of every task answered in one hour cost.
type SpendHour struct {
	Start     time.Time `json:"start"`
	Cost      float64   `json:"cost"`
	Unpriced  int       `json:"unpriced"`
	Estimated bool      `json:"estimated"`
}

// SpendSince is what every task's requests cost by the hour from since, the
// hours in order, and how many logs could not be read, whose spend is not in
// them.
type SpendSince struct {
	Hours  []SpendHour `json:"hours"`
	Unread int         `json:"unread"`
}

// Spend adds every task's requests up by the hour, from the hour holding
// since: what Home shows for today and the last seven days, added up by
// the console in its own time zone. Each task's index is brought forward to
// its log's end, so a running task counts what it has spent so far; a task
// whose log ended before since is not read again.
func (s Store) Spend(since time.Time) (SpendSince, error) {
	infos, err := s.List()
	var bad UnreadableLogs
	if err != nil && !errors.As(err, &bad) {
		return SpendSince{}, err
	}
	out := SpendSince{Hours: []SpendHour{}, Unread: len(bad)}
	from := since.Truncate(time.Hour).Unix()
	hours := map[int64]SpendHour{}
	for _, info := range infos {
		if info.LastEvent.Before(since.Truncate(time.Hour)) {
			continue
		}
		idx, _, err := s.index(info.ID)
		if err != nil {
			out.Unread++
			continue
		}
		for start, h := range idx.Totals.Hours {
			if start < from {
				continue
			}
			sum := hours[start]
			sum.Start = time.Unix(start, 0).UTC()
			sum.Cost += h.Cost
			sum.Unpriced += h.Unpriced
			sum.Estimated = sum.Estimated || h.Estimated
			hours[start] = sum
		}
	}
	for _, start := range slices.Sorted(maps.Keys(hours)) {
		out.Hours = append(out.Hours, hours[start])
	}
	return out, nil
}
