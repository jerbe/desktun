package logbook

import (
	"strings"
	"testing"
)

func TestSensitiveValuesAreRedacted(testingContext *testing.T) {
	book := New()
	book.SetSecrets("unescaped-secret")
	book.Add("error", "socks5://alice:password@127.0.0.1 password=another-secret unescaped-secret")
	message := book.Entries()[0].Message
	for _, secret := range []string{"alice", "password@", "another-secret", "unescaped-secret"} {
		if strings.Contains(message, secret) {
			testingContext.Fatal("secret leaked", message)
		}
	}
}
func TestBoundedLogBuffer(testingContext *testing.T) {
	book := New()
	for index := 0; index < 1100; index++ {
		book.Add("info", "%d", index)
	}
	if len(book.Entries()) != 1000 || book.Entries()[0].ID != 101 {
		testingContext.Fatal("unexpected ring buffer")
	}
}
