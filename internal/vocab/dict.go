package vocab

import (
	"bufio"
	"os"
	"sort"
	"strings"
	"sync"
)

// The system's word list (/usr/share/dict/words on macOS and most Linux
// systems), when there is one: a plain dictionary word is one the
// recognizer already knows, so it takes no slot unless something says it
// matters (a capital mid-sentence, a fix, a channel's name). Without the
// file only the built-in common words are left out.

// DictionaryPath is where the word list is read from, once.
var DictionaryPath = "/usr/share/dict/words"

var (
	dictOnce sync.Once
	dictMu   sync.RWMutex
	dict     []string // sorted, lowercase entries only (no proper nouns)
)

func loadDictionary() {
	f, err := os.Open(DictionaryPath)
	if err != nil {
		return
	}
	defer f.Close()
	var words []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		w := strings.TrimSpace(sc.Text())
		if w != "" && w == strings.ToLower(w) {
			words = append(words, w)
		}
	}
	sort.Strings(words)
	dictMu.Lock()
	dict = words
	dictMu.Unlock()
}

// SetDictionary replaces the word list (tests: a fixed one, so results
// don't depend on the machine). nil means none.
func SetDictionary(words []string) {
	dictOnce.Do(func() {}) // never load the file over it
	w := make([]string, 0, len(words))
	for _, x := range words {
		w = append(w, strings.ToLower(x))
	}
	sort.Strings(w)
	dictMu.Lock()
	dict = w
	dictMu.Unlock()
}

// InDictionary says whether w (any case) is a plain dictionary word, also
// with a plural or verb ending taken off ("sessions", "flushed").
func InDictionary(w string) bool {
	dictOnce.Do(loadDictionary)
	dictMu.RLock()
	defer dictMu.RUnlock()
	if len(dict) == 0 {
		return false
	}
	w = strings.ToLower(w)
	has := func(x string) bool {
		i := sort.SearchStrings(dict, x)
		return i < len(dict) && dict[i] == x
	}
	if has(w) {
		return true
	}
	for _, s := range []struct{ cut, add string }{{"ies", "y"}, {"es", ""}, {"s", ""}, {"ed", ""}, {"ed", "e"}, {"ing", ""}, {"ing", "e"}} {
		if strings.HasSuffix(w, s.cut) && len(w) > len(s.cut)+2 && has(strings.TrimSuffix(w, s.cut)+s.add) {
			return true
		}
	}
	return false
}
