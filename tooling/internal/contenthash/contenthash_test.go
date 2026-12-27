package contenthash

import "testing"

// TestCIDKnownVectors verifies the CID output against authoritative SHA-256
// test vectors (FIPS 180-2). This checks the "sha256:" prefix format and the
// hash value itself against externally known answers.
func TestCIDKnownVectors(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"", "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{"abc", "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
		{"abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq", "sha256:248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1"},
	}
	for _, c := range cases {
		if got := CID([]byte(c.input)); got != c.want {
			t.Errorf("CID(%q) = %s, want %s", c.input, got, c.want)
		}
	}
}
