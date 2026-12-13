package tests

import (
	"database/sql"
	"strings"
	"testing"
	"time"
	_ "unsafe"

	"github.com/denis1011101/super_cm_bot/app"
	_ "github.com/denis1011101/super_cm_bot/app/handlers" // для go:linkname
)

func TestHolidayAt(t *testing.T) {
	tests := []struct {
		date string
		want app.Holiday
	}{
		{"2026-12-23", app.NoHoliday},
		{"2026-12-24", app.Christmas},
		{"2026-12-25", app.Christmas},
		{"2026-12-26", app.NewYear},
		{"2026-12-31", app.NewYear},
		{"2027-01-01", app.NewYear},
		{"2027-01-02", app.NewYear},
		{"2027-01-03", app.NoHoliday},
	}
	for _, tt := range tests {
		now, err := time.Parse(time.DateOnly, tt.date)
		if err != nil {
			t.Fatal(err)
		}
		if got := app.HolidayAt(now); got != tt.want {
			t.Errorf("HolidayAt(%s) = %v, want %v", tt.date, got, tt.want)
		}
	}
}

//go:linkname spinWithRoll github.com/denis1011101/super_cm_bot/app.spinWithRoll
func spinWithRoll(pen app.Pen, roll int, diffOnly bool) app.SpinpenResult

//go:linkname spinPen github.com/denis1011101/super_cm_bot/app/handlers.spinPen
func spinPen(db *sql.DB, userID, chatID int64, holiday app.Holiday, spin func(app.Pen) app.SpinpenResult) (string, error)

// TestSpinAddPenSize_AlwaysNonNegative — SpinAddPenSize (для /giga) никогда не возвращает отрицательный Size.
func TestSpinAddPenSize_AlwaysNonNegative(t *testing.T) {
	pen := app.Pen{Size: 10, LastUpdateTime: time.Now()}
	for i := 0; i < 500; i++ {
		result := app.SpinAddPenSize(pen)
		if result.Size < 0 {
			t.Errorf("SpinAddPenSize returned negative Size=%d on iteration %d", result.Size, i)
		}
	}
}

// TestSpinAddPenSize_ProducesPositiveResults — за 500 итераций хоть один результат > 0.
// Если функция всегда возвращает 0, это баг.
func TestSpinAddPenSize_ProducesPositiveResults(t *testing.T) {
	pen := app.Pen{Size: 10, LastUpdateTime: time.Now()}
	gotPositive := false
	for i := 0; i < 500; i++ {
		if app.SpinAddPenSize(pen).Size > 0 {
			gotPositive = true
			break
		}
	}
	if !gotPositive {
		t.Error("SpinAddPenSize never returned Size > 0 in 500 iterations")
	}
}

// TestSpinDiffPenSize_AlwaysNonPositive — SpinDiffPenSize (для /unh) никогда не возвращает положительный Size.
func TestSpinDiffPenSize_AlwaysNonPositive(t *testing.T) {
	pen := app.Pen{Size: 50, LastUpdateTime: time.Now()}
	for i := 0; i < 500; i++ {
		result := app.SpinDiffPenSize(pen)
		if result.Size > 0 {
			t.Errorf("SpinDiffPenSize returned positive Size=%d on iteration %d", result.Size, i)
		}
	}
}

// TestSpinDiffPenSize_ProducesNegativeResults — за 500 итераций хоть один результат < 0.
func TestSpinDiffPenSize_ProducesNegativeResults(t *testing.T) {
	pen := app.Pen{Size: 50, LastUpdateTime: time.Now()}
	gotNegative := false
	for i := 0; i < 500; i++ {
		if app.SpinDiffPenSize(pen).Size < 0 {
			gotNegative = true
			break
		}
	}
	if !gotNegative {
		t.Error("SpinDiffPenSize never returned Size < 0 in 500 iterations")
	}
}

// TestSpinPenSize_ResultTypes — SpinPenSize возвращает только допустимые типы.
func TestSpinPenSize_ResultTypes(t *testing.T) {
	allowed := map[string]bool{"ADD": true, "DIFF": true, "ZERO": true, "RESET": true, "SWAP": true}
	pen := app.Pen{Size: 10, LastUpdateTime: time.Now()}
	for i := 0; i < 200; i++ {
		result := app.SpinPenSize(pen)
		if !allowed[result.ResultType] {
			t.Errorf("unexpected ResultType=%q on iteration %d", result.ResultType, i)
		}
	}
}

func TestPenRollBoundaries(t *testing.T) {
	pen := app.Pen{Size: 45}
	for _, roll := range []int{9_810_001, 9_900_000} {
		if got := spinWithRoll(pen, roll, false); got.ResultType != "SWAP" {
			t.Errorf("roll %d: want SWAP, got %+v", roll, got)
		}
		if got := spinWithRoll(pen, roll, true); got.ResultType == "SWAP" {
			t.Errorf("/unh should never swap on roll %d", roll)
		}
	}
	if got := spinWithRoll(pen, 9_810_000, false); got.ResultType == "SWAP" || got.ResultType == "RESET" {
		t.Errorf("expected ordinary spin, got %+v", got)
	}
	for _, diffOnly := range []bool{false, true} {
		got := spinWithRoll(pen, 9_900_001, diffOnly)
		if got.ResultType != "RESET" || got.Size != -pen.Size {
			t.Errorf("expected full reset, got %+v", got)
		}
	}
	for _, size := range []int{991, 1000, 1001} {
		if got := app.SpinPenSize(app.Pen{Size: size}); got.ResultType != "RESET" || got.Size != -size {
			t.Errorf("size %d: expected guaranteed reset, got %+v", size, got)
		}
	}
}

func TestPenSwap(t *testing.T) {
	t.Chdir(t.TempDir())
	db, err := app.InitDB()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	read := func(id int64) app.Pen {
		t.Helper()
		pen, err := app.GetUserPen(db, id, 42)
		if err != nil {
			t.Fatal(err)
		}
		return pen
	}
	swap := func(pen app.Pen) app.SpinpenResult { return spinWithRoll(pen, 9_850_000, false) }
	exec(`INSERT INTO pens (tg_pen_id, tg_chat_id, pen_name, pen_length, is_active, pen_last_update_at)
		VALUES (1, 42, 'alice', 23, FALSE, NULL),
		       (2, 42, 'bob', 71, TRUE, '2026-01-01 10:00:00'),
		       (3, 42, 'inactive', 88, FALSE, NULL),
		       (4, 99, 'elsewhere', 99, TRUE, NULL)`)

	before := read(2)
	exec(`CREATE TRIGGER reject_swap BEFORE UPDATE ON pens WHEN OLD.tg_pen_id = 2
		BEGIN SELECT RAISE(IGNORE); END`)
	if _, err := spinPen(db, 1, 42, app.NoHoliday, swap); err == nil {
		t.Fatal("expected partner write to fail")
	}
	if got := read(1); got.Size != 23 || !got.LastUpdateTime.IsZero() {
		t.Fatalf("failed swap spent a spin: %+v", got)
	}
	exec("DROP TRIGGER reject_swap")

	reply, err := spinPen(db, 1, 42, app.Christmas, swap)
	if err != nil || !strings.Contains(reply, "сайз: 71 см") || !strings.Contains(reply, "@bob забирает твои 23 см") {
		t.Fatalf("unexpected swap reply %q, err=%v", reply, err)
	}
	if got := read(1); got.Size != 71 || got.LastUpdateTime.IsZero() {
		t.Fatalf("initiator after swap: %+v", got)
	}
	if got := read(2); got.Size != 23 || !got.LastUpdateTime.Equal(before.LastUpdateTime) {
		t.Fatalf("partner after swap: %+v", got)
	}
	if reply, err := spinPen(db, 1, 42, app.NoHoliday, swap); err != nil || reply != "" {
		t.Fatalf("cooldown should block second swap: %q, %v", reply, err)
	}

	exec("UPDATE pens SET is_active = FALSE WHERE tg_pen_id = 2")
	exec("UPDATE pens SET pen_last_update_at = NULL WHERE tg_pen_id = 1")
	reply, err = spinPen(db, 1, 42, app.NoHoliday, swap)
	if err != nil || !strings.Contains(reply, "сайз") || strings.Contains(reply, "🔄") {
		t.Fatalf("expected ordinary spin with no partner: %q, %v", reply, err)
	}
	if got := read(1); got.Size < 66 || got.Size > 76 || got.LastUpdateTime.IsZero() {
		t.Fatalf("unexpected fallback spin: %+v", got)
	}
}

// TestSpinSkipAction_RarelyTrue — SpinSkipAction возвращает true редко (~1%),
// и точно не всегда true и не всегда false.
func TestSpinSkipAction_RarelyTrue(t *testing.T) {
	const n = 1000
	trueCount := 0
	for i := 0; i < n; i++ {
		if app.SpinSkipAction() {
			trueCount++
		}
	}

	// Ожидаем ~1% (randomInt > 98 из 0..99 → только 99 → 1%).
	// Проверяем что хотя бы встречается и не доминирует.
	if trueCount == 0 {
		t.Errorf("SpinSkipAction never returned true in %d iterations (expected ~1%%)", n)
	}
	if trueCount > n/5 { // >20% — явно что-то не так
		t.Errorf("SpinSkipAction returned true too often: %d/%d", trueCount, n)
	}
}

// TestSelectRandomMember_AlwaysFromList — SelectRandomMember всегда возвращает элемент из переданного слайса.
func TestSelectRandomMember_AlwaysFromList(t *testing.T) {
	members := []app.Member{
		{ID: 1, Name: "alice"},
		{ID: 2, Name: "bob"},
		{ID: 3, Name: "carol"},
	}
	ids := map[int64]bool{1: true, 2: true, 3: true}

	for i := 0; i < 300; i++ {
		m := app.SelectRandomMember(members)
		if !ids[m.ID] {
			t.Errorf("SelectRandomMember returned member not in list: %+v", m)
		}
	}
}

// TestSelectRandomMember_EmptyList — пустой список возвращает нулевой Member.
func TestSelectRandomMember_EmptyList(t *testing.T) {
	m := app.SelectRandomMember([]app.Member{})
	if m.ID != 0 || m.Name != "" {
		t.Errorf("expected zero Member for empty list, got %+v", m)
	}
}

// TestSelectRandomMember_SingleMember — единственный участник всегда выбирается.
func TestSelectRandomMember_SingleMember(t *testing.T) {
	members := []app.Member{{ID: 42, Name: "solo"}}
	for i := 0; i < 50; i++ {
		m := app.SelectRandomMember(members)
		if m.ID != 42 {
			t.Errorf("expected ID=42, got %+v", m)
		}
	}
}
