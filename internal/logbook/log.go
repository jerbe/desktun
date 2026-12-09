package logbook

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jerbe/desktun/internal/model"
)

var proxyCredential = regexp.MustCompile(`(?i)(socks5h?|https?)://[^\s/@]+(?::[^\s/@]*)?@`)
var secretField = regexp.MustCompile(`(?i)(password|token|authorization)([\s"=:]+)[^\s,;}]+`)

func Redact(message string) string {
	message = proxyCredential.ReplaceAllString(message, "$1://***@")
	message = secretField.ReplaceAllString(message, "$1$2***")
	return strings.Map(func(character rune) rune {
		if character < 32 && character != '\t' {
			return ' '
		}
		return character
	}, message)
}

type Book struct {
	mutex   sync.Mutex
	items   []model.Log
	next    uint64
	secrets []string
}

func New() *Book { return &Book{items: []model.Log{}} }

func (book *Book) SetSecrets(values ...string) {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	book.secrets = append([]string{}, values...)
}

func (book *Book) Add(level, format string, arguments ...any) {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	message := Redact(fmt.Sprintf(format, arguments...))
	for _, secret := range book.secrets {
		if secret != "" {
			message = strings.ReplaceAll(message, secret, "***")
		}
	}
	book.next++
	book.items = append(book.items, model.Log{ID: book.next, Time: time.Now(), Level: level, Message: message})
	if len(book.items) > 1000 {
		book.items = append([]model.Log{}, book.items[len(book.items)-1000:]...)
	}
}

func (book *Book) Entries() []model.Log {
	book.mutex.Lock()
	defer book.mutex.Unlock()
	return append([]model.Log{}, book.items...)
}
