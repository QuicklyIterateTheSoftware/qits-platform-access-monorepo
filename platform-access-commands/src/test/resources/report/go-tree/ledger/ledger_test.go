package ledger

import "testing"

func TestBalance(t *testing.T) {
	if got := Balance([]int{1, 2, 3}); got != 6 {
		t.Fatalf("Balance = %d, want 6", got)
	}
}

func TestWithdraw(t *testing.T) {
	t.Run("enough funds", func(t *testing.T) {
		if got, _ := Withdraw(10, 3); got != 7 {
			t.Errorf("Withdraw = %d, want 7", got)
		}
	})
	t.Run("too much", func(t *testing.T) {
		if _, err := Withdraw(1, 3); err != nil {
			t.Errorf("Withdraw failed: %v", err)
		}
	})
}

func TestSkipped(t *testing.T) {
	t.Skip("not today")
}
