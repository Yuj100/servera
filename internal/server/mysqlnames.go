package server

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// InnoDB lists its tables by the names of their files, where every character but letters, digits and _ is
// written as @ and its number in hex (my@002dapp), and letters of the common alphabets as @ and two
// characters (@1o is ü). MariaDB decodes them itself, MySQL 8 no longer does.

// mysqlLetters are the two characters and what they stand for, read out of MariaDB 12.3.
//
//go:embed mysqlnames.txt
var mysqlLetters string

var mysqlLetter = sync.OnceValue(func() map[string]rune {
	letters := map[string]rune{}
	for _, l := range strings.Fields(mysqlLetters) {
		n, _ := strconv.ParseInt(l[2:], 16, 32)
		letters[l[:2]] = rune(n)
	}
	return letters
})

// mysqlName is the name behind a file's; what cannot be decoded stays as it is.
func mysqlName(file string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(file, '@')
		if i < 0 {
			return b.String() + file
		}
		b.WriteString(file[:i])
		file = file[i+1:]
		if len(file) >= 2 {
			if r, ok := mysqlLetter()[file[:2]]; ok {
				b.WriteRune(r)
				file = file[2:]
				continue
			}
		}
		if len(file) >= 4 {
			if n, err := strconv.ParseUint(file[:4], 16, 32); err == nil && utf8.ValidRune(rune(n)) {
				b.WriteRune(rune(n))
				file = file[4:]
				continue
			}
		}
		b.WriteByte('@')
	}
}
