package holdings

import "testing"

func TestAliasAndMatch(t *testing.T) {
	for in, want := range map[string]string{
		"PT Bank Central Asia Tbk":                                       "Bank Central Asia",
		"Perusahaan Perseroan (Persero) PT Telekomunikasi Indonesia Tbk": "Telekomunikasi Indonesia",
		"Apple Inc.":         "Apple",
		"NVIDIA Corporation": "NVIDIA",
	} {
		if got := alias(in); got != want {
			t.Errorf("alias(%q) = %q, want %q", in, got, want)
		}
	}
	if !matches("Laba BBCA naik", "BBCA", "") || matches("Mau goto mana", "GOTO", "GoTo Gojek Tokopedia") ||
		!matches("Saham GoTo Gojek Tokopedia turun", "GOTO", "GoTo Gojek Tokopedia") || matches("BBCAX fund", "BBCA", "") {
		t.Fatal("matches")
	}
}
