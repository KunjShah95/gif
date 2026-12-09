package validate

import "errors"

// Age checks a person's age.
func Age(n int) error {
	if n < 0 {
		return errors.New("negative age")
	}
	if n > 150 {
		return errors.New("implausible age")
	}
	return nil
}
