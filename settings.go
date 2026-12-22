package tonkagonewsletter

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // time zones without a system database (slim images)

	"github.com/TonkaGo/TonkaGoCore/bundle"
)

const (
	hourlyLimitEnv     = "TONKAGO_NEWSLETTER_HOURLY_LIMIT"
	defaultHourlyLimit = 60
	maxHourlyLimit     = 100_000
)

// Settings control the sending speed of all campaigns together. Mails
// go out one by one with an even gap (3600 s / HourlyLimit), never in a
// burst; DailyLimit and the time window stretch long campaigns further.
type Settings struct {
	HourlyLimit int `json:"hourly_limit"`
	// DailyLimit counts the last 24 hours; 0 = no limit.
	DailyLimit int `json:"daily_limit"`
	// WindowFrom and WindowTo ("08:00", "18:00") bound the sending time
	// in Timezone; both empty = around the clock.
	WindowFrom   string `json:"window_from"`
	WindowTo     string `json:"window_to"`
	WeekdaysOnly bool   `json:"weekdays_only"`
	Timezone     string `json:"timezone"`
	// FailureLimit pauses a campaign after this many failed sends in a
	// row (a blocked sender must not keep hammering the mail server).
	FailureLimit int `json:"failure_limit"`
}

// invalid is a user error shown in the studio (HTTP 400).
func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", bundle.ErrInvalid, fmt.Sprintf(format, args...))
}

// conflict is a user error after a concurrent change (HTTP 409).
func conflict(message string) error {
	return fmt.Errorf("%w: %s", bundle.ErrConflict, message)
}

func (s Settings) validate() error {
	if s.HourlyLimit < 1 || s.HourlyLimit > maxHourlyLimit {
		return invalid("Hourly emails must be between 1 and {max}.")
	}
	if s.DailyLimit < 0 || s.DailyLimit > 10_000_000 {
		return invalid("Daily emails must be between 0 (unlimited) and 10000000.")
	}
	if s.FailureLimit < 1 || s.FailureLimit > 1000 {
		return invalid("Consecutive errors must be between 1 and 1000.")
	}
	if _, err := time.LoadLocation(s.Timezone); err != nil || s.Timezone == "" {
		return invalid("Unknown time zone. Try Europe/Zurich.")
	}
	if s.WindowFrom == "" && s.WindowTo == "" {
		return nil
	}
	from, okFrom := clockMinutes(s.WindowFrom)
	to, okTo := clockMinutes(s.WindowTo)
	if !okFrom || !okTo || from >= to {
		return invalid("Use HH:MM and end after the start time.")
	}
	return nil
}

// clockMinutes parses "HH:MM" (24:00 allowed) to minutes of the day.
func clockMinutes(value string) (int, bool) {
	hours, minutes, found := strings.Cut(value, ":")
	if !found || len(hours) != 2 || len(minutes) != 2 {
		return 0, false
	}
	h, errH := strconv.Atoi(hours)
	m, errM := strconv.Atoi(minutes)
	if errH != nil || errM != nil || h < 0 || m < 0 || m > 59 || h*60+m > 24*60 {
		return 0, false
	}
	return h*60 + m, true
}

// nextOpening returns now while sending is allowed, otherwise the next
// moment the window opens.
func (s Settings) nextOpening(now time.Time) time.Time {
	location, err := time.LoadLocation(s.Timezone)
	if err != nil {
		location = time.UTC
	}
	from, okFrom := clockMinutes(s.WindowFrom)
	to, okTo := clockMinutes(s.WindowTo)
	if !okFrom || !okTo {
		from, to = 0, 24*60
	}
	local := now.In(location)
	for day := range 8 {
		date := time.Date(local.Year(), local.Month(), local.Day()+day, 0, 0, 0, 0, location)
		if s.WeekdaysOnly && (date.Weekday() == time.Saturday || date.Weekday() == time.Sunday) {
			continue
		}
		opens := time.Date(date.Year(), date.Month(), date.Day(), from/60, from%60, 0, 0, location)
		closes := time.Date(date.Year(), date.Month(), date.Day(), to/60, to%60, 0, 0, location)
		if !now.Before(closes) {
			continue
		}
		if now.Before(opens) {
			return opens
		}
		return now
	}
	return now
}

// envHourlyLimit reads the operator default of the hourly limit; 0
// turns the dispatcher off. An invalid value turns it off as well: a
// typo must not send faster than intended.
func envHourlyLimit() int {
	raw := strings.TrimSpace(os.Getenv(hourlyLimitEnv))
	if raw == "" {
		return defaultHourlyLimit
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 0 || limit > maxHourlyLimit {
		slog.Error("newsletter sending is off: invalid "+hourlyLimitEnv, "value", raw, "max", maxHourlyLimit)
		return 0
	}
	return limit
}
