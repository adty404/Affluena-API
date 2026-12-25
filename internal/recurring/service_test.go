package recurring

import (
	"testing"
	"time"
)

func TestAdvanceNextRunAtWeeklyAndMonthly(t *testing.T) {
	weekly := time.Date(2026, 6, 12, 10, 0, 0, 0, time.UTC)
	nextWeekly, err := AdvanceNextRunAt(weekly, FrequencyWeekly, 2)
	if err != nil {
		t.Fatalf("AdvanceNextRunAt weekly returned error: %v", err)
	}
	if !nextWeekly.Equal(time.Date(2026, 6, 26, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected weekly next run: %s", nextWeekly)
	}

	monthly := time.Date(2026, 1, 31, 10, 0, 0, 0, time.UTC)
	nextMonthly, err := AdvanceNextRunAt(monthly, FrequencyMonthly, 1)
	if err != nil {
		t.Fatalf("AdvanceNextRunAt monthly returned error: %v", err)
	}
	if !nextMonthly.Equal(time.Date(2026, 2, 28, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("expected monthly next run to clamp to 2026-02-28, got %s", nextMonthly)
	}
}

func TestAdvancePastAdvancesUntilAfterNow(t *testing.T) {
	start := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	now := time.Date(2026, 6, 20, 9, 0, 0, 0, time.UTC)

	next, err := AdvancePast(start, FrequencyWeekly, 1, now)
	if err != nil {
		t.Fatalf("AdvancePast returned error: %v", err)
	}
	if !next.After(now) {
		t.Fatalf("expected next run after %s, got %s", now, next)
	}
	if !next.Equal(time.Date(2026, 6, 22, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected catch-up next run: %s", next)
	}
}

func TestAdvancePastLeavesFutureRunUnchanged(t *testing.T) {
	future := time.Date(2026, 6, 22, 9, 0, 0, 0, time.UTC)
	now := time.Date(2026, 6, 20, 9, 0, 0, 0, time.UTC)

	next, err := AdvancePast(future, FrequencyWeekly, 1, now)
	if err != nil {
		t.Fatalf("AdvancePast returned error: %v", err)
	}
	if !next.Equal(future) {
		t.Fatalf("expected future run to remain %s, got %s", future, next)
	}
}

func TestValidationRejectsBadFrequencyStatusAndInterval(t *testing.T) {
	if IsValidFrequency(Frequency("daily")) {
		t.Fatal("expected daily to be invalid for MVP")
	}
	if IsValidStatus(Status("unknown")) {
		t.Fatal("expected unknown status to be invalid")
	}
	if _, err := AdvanceNextRunAt(time.Now().UTC(), FrequencyWeekly, 0); err == nil {
		t.Fatal("expected zero interval to fail")
	}
}

func TestNextStateAfterRunKeepsStatusWhenWithinEndAt(t *testing.T) {
	current := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	endAt := time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)

	nextRunAt, status, err := NextStateAfterRun(current, FrequencyWeekly, 1, &endAt, StatusActive)
	if err != nil {
		t.Fatalf("NextStateAfterRun returned error: %v", err)
	}
	if !nextRunAt.Equal(endAt) {
		t.Fatalf("expected next run at end boundary %s, got %s", endAt, nextRunAt)
	}
	if status != StatusActive {
		t.Fatalf("expected active status at end boundary, got %s", status)
	}
}

func TestNextStateAfterRunCancelsWhenNextRunPassesEndAt(t *testing.T) {
	current := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	endAt := time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC)

	nextRunAt, status, err := NextStateAfterRun(current, FrequencyWeekly, 1, &endAt, StatusActive)
	if err != nil {
		t.Fatalf("NextStateAfterRun returned error: %v", err)
	}
	if !nextRunAt.Equal(time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected next run: %s", nextRunAt)
	}
	if status != StatusCancelled {
		t.Fatalf("expected cancelled status, got %s", status)
	}
}

func TestAdvanceNextRunAtRejectsIntervalBeyondYear9999(t *testing.T) {
	start := time.Date(2026, 1, 31, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		frequency Frequency
		interval  int
		wantError bool
	}{
		{FrequencyMonthly, 12 * (9999 - 2026), false},
		{FrequencyMonthly, 12 * (10000 - 2026), true},
		{FrequencyMonthly, 2147483647, true},
		{FrequencyWeekly, 52 * 100, false},
		{FrequencyWeekly, 15249241, true},
		{FrequencyWeekly, 2147483647, true},
	} {
		next, err := AdvanceNextRunAt(start, tc.frequency, tc.interval)
		if (err != nil) != tc.wantError {
			t.Fatalf("%s x %d: got %s err=%v, want error %v", tc.frequency, tc.interval, next, err, tc.wantError)
		}
	}
}

func TestRetryDelayGrowsWithOverdueTimeWithinBounds(t *testing.T) {
	for overdue, want := range map[time.Duration]time.Duration{
		-time.Second:        time.Minute,
		0:                   time.Minute,
		30 * time.Second:    time.Minute,
		10 * time.Minute:    10 * time.Minute,
		time.Hour:           time.Hour,
		90 * 24 * time.Hour: time.Hour,
	} {
		if got := RetryDelay(overdue); got != want {
			t.Fatalf("RetryDelay(%s) = %s, want %s", overdue, got, want)
		}
	}
}
