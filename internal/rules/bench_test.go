package rules

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/shad272/diskseer/internal/i18n"
	"github.com/shad272/diskseer/internal/model"
)

var benchmarkFindings []Finding

func BenchmarkRunFixture(b *testing.B) {
	data, err := os.ReadFile("../../testdata/snapshot-completo.json")
	if err != nil {
		b.Fatal(err)
	}
	var s model.Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchmarkFindings = Run(s, i18n.EN)
	}
}
