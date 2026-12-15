package tts

import "testing"

func TestPrepareTechnicalSpeech(t *testing.T) {
	for _, tc := range []struct{ in, locale, want string }{
		{"The API returned HTTP 403.", "en-US", "The A P I returned H T T P four oh three."},
		{"API com HTTP 403.", "pt-BR", "A P I com H T T P 403."},
		{"myAPIKey UI_test 403 HTTP 4031", "en-US", "myAPIKey UI_test 403 H T T P 4031"},
		{"A P I and JSON", "en-US", "A P I and Jason"},
	} {
		if got := Prepare(tc.in, tc.locale); got != tc.want || Prepare(got, tc.locale) != got {
			t.Errorf("%q got %q, want %q", tc.in, got, tc.want)
		}
	}
}
