package web

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"fmt"
	"testing"
)

func TestAESGCMMatchesStandard(t *testing.T) {
	key := make([]byte, 32)
	plain := []byte("GCM common-size cross-check")
	aad := []byte("associated data")
	for _, nonceSize := range []int{8, 12, 16, 20} {
		for _, tagSize := range []int{12, 13, 14, 15, 16} {
			if nonceSize != 12 && tagSize != 16 {
				continue
			}
			t.Run(fmt.Sprintf("nonce-%d-tag-%d", nonceSize, tagSize), func(t *testing.T) {
				block, err := aes.NewCipher(key)
				if err != nil {
					t.Fatal(err)
				}
				nonce := bytes.Repeat([]byte{0x5a}, nonceSize)
				var standard cipher.AEAD
				if nonceSize == 12 {
					standard, err = cipher.NewGCMWithTagSize(block, tagSize)
				} else {
					standard, err = cipher.NewGCMWithNonceSize(block, nonceSize)
				}
				if err != nil {
					t.Fatal(err)
				}
				want := standard.Seal(nil, nonce, plain, aad)
				got := aesGCMSeal(block, nonce, plain, aad, tagSize)
				if !bytes.Equal(got, want) {
					t.Fatalf("custom GCM differs from crypto/cipher")
				}
				opened, ok := aesGCMOpen(block, nonce, got, aad, tagSize)
				if !ok || !bytes.Equal(opened, plain) {
					t.Fatalf("custom GCM failed to open its output")
				}
			})
		}
	}
}
