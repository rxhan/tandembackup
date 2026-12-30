package zertifikat

import (
	"testing"
	"time"
)

func TestFaellig(t *testing.T) {
	von := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, tage := range []int{90, 64, 45} {
		bis := von.AddDate(0, 0, tage)
		if Faellig(von, bis, von.AddDate(0, 0, tage*2/3-1)) || !Faellig(von, bis, von.AddDate(0, 0, tage*2/3+1)) {
			t.Error(tage)
		}
	}
}

func TestErsatz(t *testing.T) {
	v := &Verwalter{Ordner: t.TempDir(), Domain: "example.com"}
	a, err := v.Liefern(nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := v.Liefern(nil); a != b {
		t.Fatal("Ersatz muss gleich bleiben")
	}
}
