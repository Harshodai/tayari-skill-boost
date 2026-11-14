package billing

import (
    "testing"

    "github.com/DATA-DOG/go-sqlmock"
    "tayari-backend/internal/database"
)

func TestPaidSessionIsClaimedBeforeBalanceChanges(t *testing.T) {
    t.Setenv("BILLING_ENABLED", "true")
    conn, mock, err := sqlmock.New()
    if err != nil { t.Fatal(err) }
    defer conn.Close()
    service := NewBillingService(&database.DB{Conn: conn})
    owner := "770c1748-e69d-4cec-bafb-cc4521a55f51"
    mock.ExpectBegin()
    mock.ExpectQuery("INSERT INTO public.stripe_webhook_events").
        WithArgs("evt_second", "checkout.session.async_payment_succeeded").
        WillReturnRows(sqlmock.NewRows([]string{"event_id"}).AddRow("evt_second"))
    // A different event for an already fulfilled checkout must not grant 10 more credits.
    mock.ExpectQuery("INSERT INTO public.credit_purchases").
        WithArgs(owner, "starter", "Starter", 10, 1900, "cs_same").
        WillReturnRows(sqlmock.NewRows([]string{"id"}))
    mock.ExpectCommit()
    if !service.ProcessStripeCreditPackPayment("evt_second", "checkout.session.async_payment_succeeded", "cus_test", owner, "starter", "paid", "cs_same") {
        t.Fatal("already fulfilled paid session must be acknowledged without mutation")
    }
    if err := mock.ExpectationsWereMet(); err != nil { t.Fatal(err) }
}

func TestPaidPackPurchaseAndBalanceCommitTogether(t *testing.T) {
    t.Setenv("BILLING_ENABLED", "true")
    conn, mock, err := sqlmock.New()
    if err != nil { t.Fatal(err) }
    defer conn.Close()
    service := NewBillingService(&database.DB{Conn: conn})
    owner := "770c1748-e69d-4cec-bafb-cc4521a55f51"
    mock.ExpectBegin()
    mock.ExpectQuery("INSERT INTO public.stripe_webhook_events").
        WithArgs("evt_first", "checkout.session.completed").
        WillReturnRows(sqlmock.NewRows([]string{"event_id"}).AddRow("evt_first"))
    mock.ExpectQuery("INSERT INTO public.credit_purchases").
        WithArgs(owner, "starter", "Starter", 10, 1900, "cs_first").
        WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("purchase-id"))
    mock.ExpectExec("INSERT INTO public.user_credits").WithArgs(owner, 10).
        WillReturnResult(sqlmock.NewResult(0, 1))
    mock.ExpectExec("INSERT INTO public.credit_ledger").
        WithArgs("stripe_cs_first", owner, 10, "Purchased Starter Pack (10 credits for $19.00)", "cs_first").
        WillReturnResult(sqlmock.NewResult(0, 1))
    mock.ExpectCommit()
    if !service.ProcessStripeCreditPackPayment("evt_first", "checkout.session.completed", "cus_test", owner, "starter", "paid", "cs_first") {
        t.Fatal("paid starter pack must record the purchase and grant exactly 10 credits")
    }
    if err := mock.ExpectationsWereMet(); err != nil { t.Fatal(err) }
}