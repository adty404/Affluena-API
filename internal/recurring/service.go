package recurring

import (
	"errors"
	"time"

	"affluena-api/internal/caldate"
)

type Frequency string

const (
	FrequencyWeekly  Frequency = "weekly"
	FrequencyMonthly Frequency = "monthly"
)

type Status string

const (
	StatusActive    Status = "active"
	StatusPaused    Status = "paused"
	StatusCancelled Status = "cancelled"
)

type RunType string

const (
	RunTypeManual    RunType = "manual"
	RunTypeScheduled RunType = "scheduled"
)

func AdvanceNextRunAt(current time.Time, frequency Frequency, intervalCount int) (time.Time, error) {
	if intervalCount <= 0 {
		return time.Time{}, errors.New("interval_count must be positive")
	}

	var next time.Time
	switch frequency {
	case FrequencyWeekly:
		next = current.AddDate(0, 0, 7*intervalCount)
	case FrequencyMonthly:
		next = caldate.AddMonthsClamped(current, intervalCount)
	default:
		return time.Time{}, errors.New("invalid frequency")
	}
	// JSON cannot carry a later year, and far beyond it the database driver wraps
	// around to an unrelated date.
	if next.Year() > 9999 {
		return time.Time{}, errors.New("interval_count is too large")
	}
	return next, nil
}

// RetryDelay is how long the scheduler leaves a failed rule alone: as long as the
// occurrence is overdue, but at least a minute and at most an hour. A brief
// failure clears quickly, and a lasting one costs one attempt per hour.
func RetryDelay(overdue time.Duration) time.Duration {
	return min(max(overdue, time.Minute), time.Hour)
}

func AdvancePast(current time.Time, frequency Frequency, intervalCount int, now time.Time) (time.Time, error) {
	next := current
	for !next.After(now) {
		advanced, err := AdvanceNextRunAt(next, frequency, intervalCount)
		if err != nil {
			return time.Time{}, err
		}
		next = advanced
	}
	return next, nil
}

func NextStateAfterRun(current time.Time, frequency Frequency, intervalCount int, endAt *time.Time, currentStatus Status) (time.Time, Status, error) {
	nextRunAt, err := AdvanceNextRunAt(current, frequency, intervalCount)
	if err != nil {
		return time.Time{}, "", err
	}

	nextStatus := currentStatus
	if endAt != nil && nextRunAt.After((*endAt).UTC()) {
		nextStatus = StatusCancelled
	}
	return nextRunAt, nextStatus, nil
}

func IsValidFrequency(frequency Frequency) bool {
	switch frequency {
	case FrequencyWeekly, FrequencyMonthly:
		return true
	default:
		return false
	}
}

func IsValidStatus(status Status) bool {
	switch status {
	case StatusActive, StatusPaused, StatusCancelled:
		return true
	default:
		return false
	}
}
