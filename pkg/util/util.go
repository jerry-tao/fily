package util

import "math/rand"

func GenRandomKey(length int) string {
	// generate a random key
	base := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	buf := make([]byte, length)

	for i := range buf {
		buf[i] = base[rand.Intn(len(base))]
	}

	return string(buf)
}
