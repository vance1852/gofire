package ash

import "fmt"

type LedgerEntry struct {
	LotID   int64
	DeltaKG float64
	Reason  string
}

func (e LedgerEntry) Validate() error {
	if e.LotID <= 0 || e.DeltaKG == 0 || e.Reason == "" {
		return fmt.Errorf("ledger entry invalid")
	}
	return nil
}
func ApplyLedger(balance float64, entries []LedgerEntry) (float64, error) {
	for _, e := range entries {
		if err := e.Validate(); err != nil {
			return balance, err
		}
		balance += e.DeltaKG
		if balance < 0 {
			return balance, fmt.Errorf("ledger balance negative")
		}
	}
	return balance, nil
}
