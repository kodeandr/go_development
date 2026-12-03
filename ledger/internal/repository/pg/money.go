package pg

import (
	"fmt"

	"github.com/kodeandr/go_development/ledger/domain"
)

type moneyValue domain.Money

func (m *moneyValue) Scan(src any) error {
	var value string
	switch src := src.(type) {
	case string:
		value = src
	case []byte:
		value = string(src)
	default:
		return fmt.Errorf("cannot scan %T as Money", src)
	}
	parsed, err := domain.ParseMoney(value)
	if err == nil {
		*m = moneyValue(parsed)
	}
	return err
}
