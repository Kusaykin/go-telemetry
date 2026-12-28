// Package sign подписывает данные HMAC-SHA256.
package sign

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

// Header — HTTP-заголовок с подписью тела.
const Header = "HashSHA256"

// Sum возвращает подпись data ключом key в виде hex-строки.
func Sum(data, key []byte) string {
	return hex.EncodeToString(mac(data, key))
}

// Verify сообщает, верна ли подпись sum для data. Сравнивает за постоянное время.
func Verify(data, key []byte, sum string) bool {
	got, err := hex.DecodeString(sum)
	if err != nil {
		return false
	}

	return hmac.Equal(got, mac(data, key))
}

func mac(data, key []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)

	return h.Sum(nil)
}
