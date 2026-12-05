package service

import (
	"testing"
	"time"
)

func TestCodes(t *testing.T) {
	c, err := randomCode(claimCodeLen)
	if err != nil || len(c) != claimCodeLen {
		t.Fatalf("randomCode: %q %v", c, err)
	}
	f := formatCode(c)
	if len(f) != claimCodeLen+2 || f[4] != '-' || f[9] != '-' {
		t.Errorf("formatCode salah: %q", f)
	}
	// kode yang diketik user (huruf kecil, spasi, tanda -) harus sama hash-nya
	if hashCode(normalizeCode(" "+toLower(f)+" ")) != hashCode(c) {
		t.Error("normalizeCode tidak menyamakan format kode")
	}
}

func toLower(s string) string {
	b := []byte(s)
	for i, ch := range b {
		if ch >= 'A' && ch <= 'Z' {
			b[i] = ch + 32
		}
	}
	return string(b)
}

func TestAttemptLimiter(t *testing.T) {
	l := newAttemptLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if !l.Allow(1) {
			t.Fatalf("percobaan %d harus diizinkan", i+1)
		}
	}
	if l.Allow(1) {
		t.Error("percobaan ke-4 harus ditolak")
	}
	if !l.Allow(2) {
		t.Error("user lain tidak boleh ikut terblokir")
	}
}
