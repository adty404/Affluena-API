package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"affluena-api/internal/alert"
	"affluena-api/internal/config"
	"affluena-api/internal/recurring"
	"affluena-api/internal/transaction"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Every rule here is due in early 2001 and every pass runs as of March 2001, so
// RunDue never picks up a rule left behind by another test.
var schedulerTestNow = time.Date(2001, 3, 1, 0, 0, 0, 0, time.UTC)

func TestRecurringSchedulerSetsFailingRuleAsideUntilItCanRun(t *testing.T) {
	pool, router := newSchedulerTestServer(t)
	ownerID, ownerToken := registerIntegrationAPIUser(t, router, "scheduler-owner")
	memberID, memberToken := registerIntegrationAPIUser(t, router, "scheduler-member")
	otherID, otherToken := registerIntegrationAPIUser(t, router, "scheduler-other")
	defer cleanupServerIntegrationUsers(t, pool, memberID, ownerID, otherID)

	sharedWalletID := createSchedulerWallet(t, router, ownerToken, 300000)
	memberEmail := getIntegrationUserEmail(t, router, memberToken)
	invite := func(role string) {
		t.Helper()
		assertAPIStatus(t, router, ownerToken, http.MethodPost, "/api/v1/wallets/"+sharedWalletID+"/invites",
			`{"email": "`+memberEmail+`", "role": "`+role+`"}`, http.StatusCreated)
	}
	invite("member")
	assertAPIStatus(t, router, memberToken, http.MethodPatch, "/api/v1/wallets/"+sharedWalletID+"/members/"+memberID,
		`{"status": "joined"}`, http.StatusOK)
	failingRuleID := createSchedulerRule(t, router, memberToken, sharedWalletID, "2001-01-10T00:00:00Z", 50000, "monthly")

	otherWalletID := createSchedulerWallet(t, router, otherToken, 100000)
	otherRuleID := createSchedulerRule(t, router, otherToken, otherWalletID, "2001-02-10T00:00:00Z", 1000, "monthly")

	// A viewer may not record transactions, so the member's rule cannot run.
	invite("viewer")

	repo := newSchedulerTestRepository(pool)
	runs, err := repo.RunDue(context.Background(), schedulerTestNow, 20)
	if err == nil || !strings.Contains(err.Error(), failingRuleID) || strings.Contains(err.Error(), otherRuleID) {
		t.Fatalf("expected the error to name only rule %s, got %v", failingRuleID, err)
	}
	if len(runs) != 1 || runs[0].RuleID != otherRuleID {
		t.Fatalf("expected only the healthy rule to run, got %+v", runs)
	}
	assertWalletBalance(t, router, otherToken, otherWalletID, 99000)
	assertWalletBalance(t, router, ownerToken, sharedWalletID, 300000)
	assertSchedulerRule(t, router, memberToken, failingRuleID, "2001-01-10T00:00:00Z")
	assertRecurringRunCount(t, pool, failingRuleID, 0)
	if alerts := schedulerAlerts(t, router, memberToken); len(alerts) != 1 || alerts[0].ActionPath != "/recurring/"+failingRuleID {
		t.Fatalf("expected the member to see the failing rule, got %+v", alerts)
	}
	if alerts := schedulerAlerts(t, router, otherToken); len(alerts) != 0 {
		t.Fatalf("expected no alert for the other user, got %+v", alerts)
	}

	runs, err = repo.RunDue(context.Background(), schedulerTestNow.Add(59*time.Minute), 20)
	if err != nil || len(runs) != 0 {
		t.Fatalf("expected no new attempt within the hour, got %+v err=%v", runs, err)
	}

	// Nobody has to touch the rule: it catches up once the access is back.
	invite("member")
	runs, err = repo.RunDue(context.Background(), schedulerTestNow.Add(time.Hour), 20)
	if err != nil || len(runs) != 2 {
		t.Fatalf("expected both missed occurrences to run, got %+v err=%v", runs, err)
	}
	assertWalletBalance(t, router, ownerToken, sharedWalletID, 200000)
	assertSchedulerRule(t, router, memberToken, failingRuleID, "2001-03-10T00:00:00Z")
	if alerts := schedulerAlerts(t, router, memberToken); len(alerts) != 0 {
		t.Fatalf("expected the alert to be gone, got %+v", alerts)
	}
}

func TestRecurringSchedulerRunsEditedRuleWithoutWaiting(t *testing.T) {
	pool, router := newSchedulerTestServer(t)
	userID, token := registerIntegrationAPIUser(t, router, "scheduler-edited")
	defer cleanupServerIntegrationUsers(t, pool, userID)

	// The transfer overflows the destination balance after the source was charged.
	const nearMaxBalance = 9223372036854775000
	sourceID := createSchedulerWallet(t, router, token, 100000)
	fullWalletID := createAPIResource(t, router, token, "/api/v1/wallets",
		`{"name": "Full wallet", "type": "bank", "currency_code": "IDR", "balance_minor": `+strconv.FormatInt(nearMaxBalance, 10)+`}`)
	body := func(amount string) string {
		return `{
			"name": "Scheduler transfer", "type": "transfer", "wallet_id": "` + sourceID + `", "to_wallet_id": "` + fullWalletID + `",
			"amount_minor": ` + amount + `, "frequency": "monthly", "next_run_at": "2001-02-10T00:00:00Z"
		}`
	}
	ruleID := createAPIResource(t, router, token, "/api/v1/recurring-transactions", body("5000"))

	repo := newSchedulerTestRepository(pool)
	if runs, err := repo.RunDue(context.Background(), schedulerTestNow, 20); err == nil || len(runs) != 0 {
		t.Fatalf("expected the transfer to fail, got %+v err=%v", runs, err)
	}
	assertWalletBalance(t, router, token, sourceID, 100000)
	assertWalletBalance(t, router, token, fullWalletID, nearMaxBalance)
	assertRecurringRunCount(t, pool, ruleID, 0)

	performAPIRequest(t, router, token, http.MethodPut, "/api/v1/recurring-transactions/"+ruleID, body("100"), http.StatusOK)
	if runs, err := repo.RunDue(context.Background(), schedulerTestNow, 20); err != nil || len(runs) != 1 {
		t.Fatalf("expected the edited rule to run at once, got %+v err=%v", runs, err)
	}
	assertWalletBalance(t, router, token, sourceID, 99900)
	assertWalletBalance(t, router, token, fullWalletID, nearMaxBalance+100)
}

func TestRecurringSchedulerRetriesWithinAMinuteAfterBriefFailure(t *testing.T) {
	pool, router := newSchedulerTestServer(t)
	busyUserID, busyToken := registerIntegrationAPIUser(t, router, "scheduler-busy")
	otherID, otherToken := registerIntegrationAPIUser(t, router, "scheduler-busy-other")
	defer cleanupServerIntegrationUsers(t, pool, busyUserID, otherID)

	busyWalletID := createSchedulerWallet(t, router, busyToken, 100000)
	busyRuleID := createSchedulerRule(t, router, busyToken, busyWalletID, "2001-02-28T23:59:30Z", 1000, "monthly")
	otherWalletID := createSchedulerWallet(t, router, otherToken, 100000)
	createSchedulerRule(t, router, otherToken, otherWalletID, "2001-02-28T23:59:45Z", 1000, "monthly")

	// Another transaction holds the wallet row, and the scheduler's connections
	// give up on a lock quickly.
	ctx := context.Background()
	poolConfig, err := pgxpool.ParseConfig(os.Getenv("AFFLUENA_API_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatalf("parse integration database url: %v", err)
	}
	poolConfig.ConnConfig.RuntimeParams["lock_timeout"] = "200ms"
	impatientPool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatalf("open impatient pool: %v", err)
	}
	defer impatientPool.Close()
	blocker, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin blocking transaction: %v", err)
	}
	defer blocker.Rollback(ctx)
	if _, err := blocker.Exec(ctx, `SELECT 1 FROM wallets WHERE id = $1 FOR UPDATE`, busyWalletID); err != nil {
		t.Fatalf("lock wallet: %v", err)
	}

	repo := newSchedulerTestRepository(impatientPool)
	runs, err := repo.RunDue(ctx, schedulerTestNow, 20)
	if err == nil || !strings.Contains(err.Error(), busyRuleID) || len(runs) != 1 {
		t.Fatalf("expected the busy rule to fail and the other to run, got %+v err=%v", runs, err)
	}
	assertWalletBalance(t, router, otherToken, otherWalletID, 99000)

	if err := blocker.Rollback(ctx); err != nil {
		t.Fatalf("release wallet: %v", err)
	}
	runs, err = repo.RunDue(ctx, schedulerTestNow.Add(time.Minute), 20)
	if err != nil || len(runs) != 1 || runs[0].RuleID != busyRuleID {
		t.Fatalf("expected the rule to run a minute later, got %+v err=%v", runs, err)
	}
	assertWalletBalance(t, router, busyToken, busyWalletID, 99000)
}

func TestRecurringSchedulerServesEveryUserBeforeBacklogs(t *testing.T) {
	pool, router := newSchedulerTestServer(t)

	// More users with a long backlog than fit in one batch.
	const limit = 2
	for i := range limit + 1 {
		userID, token := registerIntegrationAPIUser(t, router, "scheduler-backlog-"+strconv.Itoa(i))
		defer cleanupServerIntegrationUsers(t, pool, userID)
		createSchedulerRule(t, router, token, createSchedulerWallet(t, router, token, 100000), "2000-01-01T00:00:00Z", 10, "weekly")
	}
	lastID, lastToken := registerIntegrationAPIUser(t, router, "scheduler-last")
	defer cleanupServerIntegrationUsers(t, pool, lastID)
	lastWalletID := createSchedulerWallet(t, router, lastToken, 100000)
	createSchedulerRule(t, router, lastToken, lastWalletID, "2001-02-10T00:00:00Z", 1000, "monthly")

	repo := newSchedulerTestRepository(pool)
	runs, err := repo.RunDue(context.Background(), schedulerTestNow, limit)
	if err != nil || len(runs) != limit+2 {
		t.Fatalf("expected one run for each of the %d users, got %d err=%v", limit+2, len(runs), err)
	}
	assertWalletBalance(t, router, lastToken, lastWalletID, 99000)

	// With fewer users than the limit, backlogs fill the rest of the batch.
	runs, err = repo.RunDue(context.Background(), schedulerTestNow, 7)
	if err != nil || len(runs) != 7 {
		t.Fatalf("expected the backlogs to fill the batch, got %d runs err=%v", len(runs), err)
	}
}

func TestRecurringRuleRejectsIntervalBeyondYear9999(t *testing.T) {
	pool, router := newSchedulerTestServer(t)
	userID, token := registerIntegrationAPIUser(t, router, "scheduler-interval")
	defer cleanupServerIntegrationUsers(t, pool, userID)

	walletID := createSchedulerWallet(t, router, token, 100000)
	assertAPIStatus(t, router, token, http.MethodPost, "/api/v1/recurring-transactions", `{
		"name": "Huge interval", "type": "adjustment", "wallet_id": "`+walletID+`", "amount_minor": 1000,
		"frequency": "weekly", "interval_count": 15249241, "next_run_at": "2019-12-31T04:00:54.775808Z"
	}`, http.StatusBadRequest)
}

func newSchedulerTestServer(t *testing.T) (*pgxpool.Pool, http.Handler) {
	t.Helper()
	pool := openServerIntegrationPool(t)
	return pool, NewRouter(config.Config{
		Env:                  "production",
		JWTSecret:            "recurring-scheduler-secret",
		AccessTokenDuration:  time.Hour,
		RefreshTokenDuration: 24 * time.Hour,
	}, pool)
}

func newSchedulerTestRepository(pool *pgxpool.Pool) *recurring.Repository {
	return recurring.NewRepository(pool, transaction.NewRepository(pool))
}

func createSchedulerWallet(t *testing.T, router http.Handler, token string, balance int64) string {
	t.Helper()
	return createAPIResource(t, router, token, "/api/v1/wallets",
		`{"name": "Scheduler wallet", "type": "bank", "currency_code": "IDR", "balance_minor": `+strconv.FormatInt(balance, 10)+`}`)
}

func createSchedulerRule(t *testing.T, router http.Handler, token string, walletID string, nextRunAt string, amount int64, frequency string) string {
	t.Helper()
	categoryID := createAPIResource(t, router, token, "/api/v1/categories", `{"name": "Scheduler category", "type": "expense"}`)
	return createAPIResource(t, router, token, "/api/v1/recurring-transactions", `{
		"name": "Scheduler rule",
		"type": "expense",
		"wallet_id": "`+walletID+`",
		"category_id": "`+categoryID+`",
		"amount_minor": `+strconv.FormatInt(amount, 10)+`,
		"frequency": "`+frequency+`",
		"next_run_at": "`+nextRunAt+`"
	}`)
}

// schedulerAlerts returns the caller's alerts about recurring rules.
func schedulerAlerts(t *testing.T, router http.Handler, token string) []alert.Alert {
	t.Helper()
	var feed struct {
		Alerts []alert.Alert `json:"alerts"`
	}
	if err := json.Unmarshal(performAPIRequest(t, router, token, http.MethodGet, "/api/v1/alerts", "", http.StatusOK), &feed); err != nil {
		t.Fatalf("parse alerts: %v", err)
	}
	var recurringAlerts []alert.Alert
	for _, item := range feed.Alerts {
		if item.Type == "recurring" {
			recurringAlerts = append(recurringAlerts, item)
		}
	}
	return recurringAlerts
}

func assertSchedulerRule(t *testing.T, router http.Handler, token string, ruleID string, nextRunAt string) {
	t.Helper()
	var rule recurring.Rule
	body := performAPIRequest(t, router, token, http.MethodGet, "/api/v1/recurring-transactions/"+ruleID, "", http.StatusOK)
	if err := json.Unmarshal(body, &rule); err != nil {
		t.Fatalf("parse recurring rule: %v", err)
	}
	if got := rule.NextRunAt.UTC().Format(time.RFC3339); rule.Status != recurring.StatusActive || got != nextRunAt {
		t.Fatalf("expected an active rule due %s, got %s due %s", nextRunAt, rule.Status, got)
	}
}

func assertRecurringRunCount(t *testing.T, pool *pgxpool.Pool, ruleID string, want int) {
	t.Helper()
	var got int
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM recurring_transaction_runs WHERE rule_id = $1`, ruleID).Scan(&got); err != nil {
		t.Fatalf("count recurring runs: %v", err)
	}
	if got != want {
		t.Fatalf("expected %d runs for rule %s, got %d", want, ruleID, got)
	}
}
