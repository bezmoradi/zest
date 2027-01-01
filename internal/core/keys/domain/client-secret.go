package domain

import "fmt"

const MaxClientSecretBytes = 4096

func CheckClientSecretLength(value string) error {
	if len(value) > MaxClientSecretBytes {
		return fmt.Errorf("the client secret is longer than %d bytes, the most Zest takes", MaxClientSecretBytes)
	}
	return nil
}
