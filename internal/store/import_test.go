package store

import (
	"context"
	"testing"
)

func TestImportPreviewAndCommitAreIdempotent(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	base := ImportRowInput{
		RowNo: 1, OccurredOn: "2026-12-01", Kind: "expense", AmountMinor: 6800,
		CurrencyCode: "CNY", CategoryID: "cat_food", Payee: "某某餐厅", Note: "午餐",
		ExternalID: "EXT-001", Fingerprint: "fp-001", RawJSON: "{}", Valid: true,
	}
	dup := base
	dup.RowNo = 2
	invalid := base
	invalid.RowNo = 3
	invalid.ExternalID = "EXT-003"
	invalid.Fingerprint = "fp-003"
	invalid.Valid = false
	invalid.Error = "missing date"

	batch, rows, err := st.CreateImportBatch(ctx, testLedger, ImportBatchInput{
		Filename: "alipay.csv", Format: "alipay", Encoding: "gb18030",
		AccountID: "acc_cash", FileHash: "hash", MappingJSON: "{}",
		Rows: []ImportRowInput{base, dup, invalid},
	})
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	if batch.RowOK != 1 || batch.RowDuplicate != 1 || batch.RowInvalid != 1 {
		t.Fatalf("counts: %+v", batch)
	}
	if len(rows) != 3 || rows[1].Status != "duplicate" || rows[2].Status != "invalid" {
		t.Fatalf("rows: %+v", rows)
	}

	result, err := st.CommitImportBatch(ctx, testLedger, batch.ID, "")
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if result.Imported != 1 || result.Duplicates != 1 || result.Failed != 1 {
		t.Fatalf("result: %+v", result)
	}
	if n := countRows(t, st, `SELECT COUNT(1) FROM transactions WHERE external_id = 'EXT-001'`); n != 1 {
		t.Fatalf("imported rows = %d, want 1", n)
	}
	tx, err := st.GetTransaction(ctx, testLedger, firstID(t, st, "EXT-001"))
	if err != nil {
		t.Fatalf("load imported transaction: %v", err)
	}
	if tx.Payee != "某某餐厅" || tx.CategoryID == nil || *tx.CategoryID != "cat_food" {
		t.Fatalf("unexpected transaction: %+v", tx)
	}

	again, err := st.CommitImportBatch(ctx, testLedger, batch.ID, "")
	if err != nil {
		t.Fatalf("second commit: %v", err)
	}
	if again.Imported != 1 {
		t.Fatalf("second commit imported = %d", again.Imported)
	}
	if n := countRows(t, st, `SELECT COUNT(1) FROM transactions`); n != 1 {
		t.Fatalf("transactions after second commit = %d, want 1", n)
	}

	// A new file with the same fingerprint is rejected as a duplicate.
	second := base
	second.ExternalID = "EXT-009"
	second.Fingerprint = "fp-001"
	secondBatch, _, err := st.CreateImportBatch(ctx, testLedger, ImportBatchInput{
		Filename: "second.csv", Format: "generic", AccountID: "acc_cash",
		Rows: []ImportRowInput{second},
	})
	if err != nil {
		t.Fatalf("second batch: %v", err)
	}
	if secondBatch.RowDuplicate != 1 {
		t.Fatalf("fingerprint duplicate not detected: %+v", secondBatch)
	}
}

func firstID(t *testing.T, st *Store, externalID string) string {
	t.Helper()
	var id string
	if err := st.DB().QueryRow(
		`SELECT id FROM transactions WHERE external_id = ? LIMIT 1`, externalID).Scan(&id); err != nil {
		t.Fatalf("find transaction: %v", err)
	}
	return id
}

func TestImportRowCategoryOverride(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	row := ImportRowInput{
		RowNo: 1, OccurredOn: "2026-12-07", Kind: "expense", AmountMinor: 2500,
		CurrencyCode: "CNY", CategoryID: "cat_other", Payee: "某店",
		ExternalID: "EXT-CAT", Fingerprint: "fp-cat", Valid: true,
	}
	batch, _, err := st.CreateImportBatch(ctx, testLedger, ImportBatchInput{
		Filename: "cat.csv", Format: "generic", AccountID: "acc_cash",
		Rows: []ImportRowInput{row},
	})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	rows, err := st.ImportRows(ctx, testLedger, batch.ID, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows: %+v err=%v", rows, err)
	}
	updated, err := st.UpdateImportRowCategory(ctx, testLedger, batch.ID, rows[0].ID, "cat_food")
	if err != nil {
		t.Fatalf("update category: %v", err)
	}
	if updated.CategoryID == nil || *updated.CategoryID != "cat_food" {
		t.Fatalf("category = %v", updated.CategoryID)
	}
	if _, err := st.UpdateImportRowCategory(ctx, testLedger, batch.ID, rows[0].ID, "cat_salary"); err == nil {
		t.Fatal("income category on expense row must fail")
	}

	if _, err := st.CommitImportBatch(ctx, testLedger, batch.ID, ""); err != nil {
		t.Fatalf("commit: %v", err)
	}
	tx, err := st.GetTransaction(ctx, testLedger, firstID(t, st, "EXT-CAT"))
	if err != nil {
		t.Fatalf("load transaction: %v", err)
	}
	if tx.CategoryID == nil || *tx.CategoryID != "cat_food" {
		t.Fatalf("committed category = %v, want cat_food", tx.CategoryID)
	}
	if _, err := st.UpdateImportRowCategory(ctx, testLedger, batch.ID, rows[0].ID, "cat_food"); err == nil {
		t.Fatal("committed batch must be read-only")
	}
}
