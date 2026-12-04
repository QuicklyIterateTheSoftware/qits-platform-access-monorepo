package ledger

import "errors"

// Balance sums the amounts.
func Balance(amounts []int) int {
	total := 0
	for _, a := range amounts {
		total += a
	}
	return total
}

// Withdraw takes amount from balance.
func Withdraw(balance, amount int) (int, error) {
	if amount > balance {
		return balance, errors.New("insufficient funds")
	}
	return balance - amount, nil
}

// Never is not tested.
func Never() string {
	return "never"
}
