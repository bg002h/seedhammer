package seal

import "errors"

// ErrTitles matches every *TitlesError (S1b §14.4's ten checks).
var ErrTitles = errors.New("seal: the titles record is refused")

// TitlesError is one of §14.4's ten checks failing.
type TitlesError struct {
	Check   int // 1 to 10, §14.4's table
	Line    int // check 6
	Index   int // checks 8 and 10
	Titles  int // check 9
	Secrets int // check 9
	Title   string
	Letter  rune
}

func (e *TitlesError) Error() string        { return "" }
func (e *TitlesError) Is(target error) bool { return target == ErrTitles }

var (
	ms1LetterEntropyHook func([]byte)
	titlesRefusalHook    func(admitted []AdmittedRecord)
)

func IsTitle(t string) bool             { return false }
func TitleLetter(t string) (rune, bool) { return 0, false }
func ms1Letter(rec []byte) (rune, bool) { return 0, false }
