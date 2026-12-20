package privilegedsave

import "testing"

func TestQuoteWindowsArgumentMatchesCRTRules(t *testing.T) {
	cases := map[string]string{
		"plain":                        "plain",
		"":                             `""`,
		"two words":                    `"two words"`,
		`C:\Program Files\VivaPad\a`:   `"C:\Program Files\VivaPad\a"`,
		`C:\trailing\`:                 `C:\trailing\`,
		`C:\space dir\`:                `"C:\space dir\\"`,
		`a"b`:                          `"a\"b"`,
		`a\"b`:                         `"a\\\"b"`,
		`C:\path with spaces\"quoted"`: `"C:\path with spaces\\\"quoted\""`,
		"tab\tseparated":               `"tab	separated"`,
		"猫 file.txt":                   `"猫 file.txt"`,
		`\\server\share\file`:          `\\server\share\file`,
	}
	for value, want := range cases {
		if got := quoteWindowsArgument(value); got != want {
			t.Fatalf("quoteWindowsArgument(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestOneShotParametersNeedNoEscaping(t *testing.T) {
	request := Request{Target: `C:\Windows\System32\drivers\etc\hosts`, Payload: `C:\Temp\stage`, Before: [32]byte{1}, After: [32]byte{2}}
	encoded, err := request.Encode()
	if err != nil {
		t.Fatal(err)
	}
	parameters := oneShotFlag + " " + encoded
	if result := quoteWindowsArgument(encoded); result != encoded {
		t.Fatalf("base64 request unexpectedly requires quoting: %q", result)
	}
	if got := quoteWindowsArgument(parameters); got == parameters {
		t.Fatal("flag separator should require quoting if passed as one argument")
	}
}
