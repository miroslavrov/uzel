package eval

import (
	"testing"

	"github.com/miroslavrov/uzel/internal/rules"
)

// Скорость правил на чистом тексте в 100 КБ.
func BenchmarkScan(b *testing.B) {
	e, err := rules.New(Dictionary)
	if err != nil {
		b.Fatal(err)
	}
	text := cleanText(100<<10, 1)
	b.SetBytes(int64(len(text)))
	for i := 0; i < b.N; i++ {
		e.Scan(text)
	}
}
