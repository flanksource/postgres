package pkg

import "fmt"

const (
	MinMajor     = 16
	DefaultMajor = 19
)

func ValidateUpgrade(current, target int) error {
	switch {
	case current == 14 || current == 15:
		return fmt.Errorf("PostgreSQL %d is unsupported. Use the previous image to upgrade to 16 or 17 first", current)
	case current < MinMajor || current > DefaultMajor || target < MinMajor || target > DefaultMajor:
		return fmt.Errorf("unsupported PostgreSQL upgrade %d to %d (supported versions %d-%d)", current, target, MinMajor, DefaultMajor)
	case target < current:
		return fmt.Errorf("cannot downgrade PostgreSQL %d to %d", current, target)
	}
	return nil
}
