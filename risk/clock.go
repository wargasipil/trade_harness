package risk

import "time"

// Clock gives the time every rule is judged at. Live it is the wall clock;
// in a replay it is the market time of the newest tick, so a replay judges
// sessions, days and news windows as they were.
type Clock func() time.Time

// WallClock is time.Now.
func WallClock() time.Time { return time.Now() }

// dayStart is the latest moment at or before now where the local clock
// (config offset) reads DayStart, and the day's key (its local date).
func (c Config) dayStart(now time.Time) (time.Time, string) {
	loc := c.Location()
	ds, _ := parseClock(c.DayStart)
	l := now.In(loc)
	mid := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
	start := mid.Add(time.Duration(ds) * time.Minute)
	if start.After(now) {
		start = start.AddDate(0, 0, -1)
	}
	return start, start.Format("2006-01-02")
}

// session reports whether now is inside the window, and if so when this
// session began and its key (the local date and time it began).
func (c Config) session(w *Window, now time.Time) (in bool, start time.Time, key string) {
	s, e, err := w.minutes()
	if err != nil {
		return false, time.Time{}, ""
	}
	loc := c.Location()
	l := now.In(loc)
	mid := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
	tod := l.Hour()*60 + l.Minute()
	at := func(day time.Time, m int) time.Time { return day.Add(time.Duration(m) * time.Minute) }
	if e > s { // same day, e may be 24:00
		if tod >= s && tod < e {
			start = at(mid, s)
		}
	} else { // runs past midnight
		switch {
		case tod >= s:
			start = at(mid, s)
		case tod < e:
			start = at(mid.AddDate(0, 0, -1), s)
		}
	}
	if start.IsZero() {
		return false, time.Time{}, ""
	}
	return true, start, start.Format("2006-01-02T15:04")
}
