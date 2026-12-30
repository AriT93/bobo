package web

// The natives of crypto.subtle. The module checks what a script gave; these
// trust nothing about sizes, which bound the time they take.

import (
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash"
	"math/big"
	"strings"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// The largest RSA keys. Making and using larger ones takes too long for a
// call that nothing can interrupt.
const (
	maxRSAGenerate = 4096
	maxRSA         = 8192
)

func hashNamed(name string) (func() hash.Hash, crypto.Hash) {
	switch name {
	case "SHA-1":
		return sha1.New, crypto.SHA1
	case "SHA-384":
		return sha512.New384, crypto.SHA384
	case "SHA-512":
		return sha512.New, crypto.SHA512
	}
	return sha256.New, crypto.SHA256
}

var errOperation = &idl.DOMException{Name: "OperationError", Message: "the operation failed"}
var errData = &idl.DOMException{Name: "DataError", Message: "the key data is not valid"}

// cryptoArgs reads the arguments of a native.
type cryptoArgs struct {
	c   *js.Call
	err error
}

func (a *cryptoArgs) string(i int) string {
	s, err := str0(a.c, i)
	a.err = errors.Join(a.err, err)
	return s
}

func (a *cryptoArgs) bytes(i int) []byte {
	b, err := bytesArg(a.c, i)
	a.err = errors.Join(a.err, err)
	return b
}

func (a *cryptoArgs) int(i int) int {
	f, err := a.c.Realm.ToNumber(a.c.Arg(i))
	a.err = errors.Join(a.err, err)
	if !(f >= 0 && f <= 1<<32) {
		return 0
	}
	return int(f)
}

func (a *cryptoArgs) bool(i int) bool { return a.c.Realm.Runtime().ToBool(a.c.Arg(i)) }

// throw turns an error of this package into what a script sees.
func throw(err error) error {
	var d *idl.DOMException
	if errors.As(err, &d) {
		return idl.NewDOMException(d.Name, "%s", d.Message)
	}
	return err
}

func (n *natives) crypto() {
	w := n.w
	// add makes a native whose result is bytes or a value.
	add := func(name string, args int, f func(a *cryptoArgs) (any, error)) {
		n.add(name, args, func(c *js.Call) (js.Value, error) {
			a := &cryptoArgs{c: c}
			out, err := f(a)
			if a.err != nil {
				return js.Undefined, a.err
			}
			if err != nil {
				return js.Undefined, w.exception(c.Realm, throw(err))
			}
			return cryptoValue(c.Realm, out)
		})
	}
	add("byteLength", 1, func(a *cryptoArgs) (any, error) { return len(a.bytes(0)), nil })
	// take(bytes, count) copies the first of them.
	add("take", 2, func(a *cryptoArgs) (any, error) {
		b, n := a.bytes(0), a.int(1)
		return append([]byte{}, b[:min(n, len(b))]...), nil
	})
	add("same", 2, func(a *cryptoArgs) (any, error) {
		return subtle.ConstantTimeCompare(a.bytes(0), a.bytes(1)) == 1, nil
	})
	add("unb64url", 1, func(a *cryptoArgs) (any, error) {
		s := a.string(0)
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil || strings.ContainsAny(s, "\r\n") {
			return nil, errData
		}
		return b, nil
	})
	add("digest", 2, func(a *cryptoArgs) (any, error) {
		newHash, _ := hashNamed(a.string(0))
		h := newHash()
		h.Write(a.bytes(1))
		return h.Sum(nil), nil
	})
	add("hmac", 3, func(a *cryptoArgs) (any, error) {
		newHash, _ := hashNamed(a.string(0))
		h := hmac.New(newHash, a.bytes(1))
		h.Write(a.bytes(2))
		return h.Sum(nil), nil
	})
	add("aesgcm", 6, func(a *cryptoArgs) (any, error) {
		encrypt, key, iv, data, extra, tag := a.bool(0), a.bytes(1), a.bytes(2), a.bytes(3), a.bytes(4), a.int(5)
		block, err := aes.NewCipher(key)
		if err != nil || len(iv) == 0 {
			return nil, errOperation
		}
		plainSize := len(data)
		if !encrypt {
			plainSize -= tag
		}
		if !validGCMTagSize(tag) || plainSize < 0 || plainSize > (1<<36)-32 || len(extra) > (1<<61)-1 || len(iv) > (1<<61)-1 {
			return nil, errOperation
		}
		if len(iv) == 12 && tag >= 12 || tag == 16 {
			var g cipher.AEAD
			if len(iv) == 12 {
				g, err = cipher.NewGCMWithTagSize(block, tag)
			} else {
				g, err = cipher.NewGCMWithNonceSize(block, len(iv))
			}
			if err != nil {
				return nil, errOperation
			}
			if encrypt {
				return g.Seal(nil, iv, data, extra), nil
			}
			out, err := g.Open(nil, iv, data, extra)
			if err != nil {
				return nil, errOperation
			}
			return out, nil
		}
		if encrypt {
			return aesGCMSeal(block, iv, data, extra, tag), nil
		}
		out, ok := aesGCMOpen(block, iv, data, extra, tag)
		if !ok {
			return nil, errOperation
		}
		return out, nil
	})
	add("aeskw", 3, func(a *cryptoArgs) (any, error) {
		encrypt, key, data := a.bool(0), a.bytes(1), a.bytes(2)
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, errOperation
		}
		if encrypt {
			if len(data) < 16 || len(data)%8 != 0 {
				return nil, errOperation
			}
			return aesKeyWrap(block, data), nil
		}
		out, ok := aesKeyUnwrap(block, data)
		if !ok {
			return nil, errOperation
		}
		return out, nil
	})
	add("aescbc", 4, func(a *cryptoArgs) (any, error) {
		encrypt, key, iv, data := a.bool(0), a.bytes(1), a.bytes(2), a.bytes(3)
		block, err := aes.NewCipher(key)
		if err != nil || len(iv) != aes.BlockSize {
			return nil, errOperation
		}
		if encrypt {
			pad := aes.BlockSize - len(data)%aes.BlockSize
			for range pad {
				data = append(data, byte(pad))
			}
			cipher.NewCBCEncrypter(block, iv).CryptBlocks(data, data)
			return data, nil
		}
		if len(data) == 0 || len(data)%aes.BlockSize != 0 {
			return nil, errOperation
		}
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(data, data)
		pad := int(data[len(data)-1])
		if pad == 0 || pad > aes.BlockSize {
			return nil, errOperation
		}
		for _, b := range data[len(data)-pad:] {
			if int(b) != pad {
				return nil, errOperation
			}
		}
		return data[:len(data)-pad], nil
	})
	add("aesctr", 4, func(a *cryptoArgs) (any, error) {
		key, counter, bits, data := a.bytes(0), a.bytes(1), a.int(2), a.bytes(3)
		block, err := aes.NewCipher(key)
		if err != nil || len(counter) != aes.BlockSize || bits < 1 || bits > 128 {
			return nil, errOperation
		}
		blocks := (len(data) + aes.BlockSize - 1) / aes.BlockSize
		if bits < 31 && blocks > 1<<bits {
			return nil, errOperation
		}
		// Only the low bits of the block count, so split where they wrap.
		low := binary.BigEndian.Uint64(counter[8:])
		mask := ^uint64(0)
		if bits < 64 {
			mask = 1<<bits - 1
		}
		first := len(data)
		if left := mask - low&mask; bits < 64 && left < uint64(blocks) {
			first = min(int(left+1)*aes.BlockSize, len(data))
		}
		cipher.NewCTR(block, counter).XORKeyStream(data[:first], data[:first])
		if first < len(data) {
			next := append([]byte{}, counter...)
			binary.BigEndian.PutUint64(next[8:], low&^mask)
			cipher.NewCTR(block, next).XORKeyStream(data[first:], data[first:])
		}
		return data, nil
	})
	add("pbkdf2", 5, func(a *cryptoArgs) (any, error) {
		newHash, _ := hashNamed(a.string(0))
		return pbkdf2(w.rt.Context(), hmac.New(newHash, a.bytes(1)), a.bytes(2), a.int(3), min(a.int(4), 1<<17))
	})
	add("hkdf", 5, func(a *cryptoArgs) (any, error) {
		newHash, _ := hashNamed(a.string(0))
		out, err := hkdf.Key(newHash, a.bytes(1), a.bytes(2), string(a.bytes(3)), a.int(4))
		if err != nil {
			return nil, errOperation
		}
		return out, nil
	})
	add("keyGenerate", 2, func(a *cryptoArgs) (any, error) {
		kind, bits := a.string(0), a.int(1)
		var private, public any
		if kind == "RSA" {
			if bits < 1024 || bits > maxRSAGenerate {
				return nil, errOperation
			}
			k, err := rsa.GenerateKey(rand.Reader, bits)
			if err != nil {
				return nil, errOperation
			}
			private, public = k, &k.PublicKey
		} else {
			curve := curveNamed(kind)
			if curve == nil {
				return nil, &idl.DOMException{Name: "NotSupportedError", Message: "the curve is not supported"}
			}
			k, err := ecdsa.GenerateKey(curve, rand.Reader)
			if err != nil {
				return nil, errOperation
			}
			private, public = k, &k.PublicKey
		}
		p8, err := x509.MarshalPKCS8PrivateKey(private)
		if err != nil {
			return nil, errOperation
		}
		spki, err := x509.MarshalPKIXPublicKey(public)
		return [][]byte{p8, spki}, err
	})
	// keyImport(format, data, algorithm, curve) gives [type, der].
	add("keyImport", 4, func(a *cryptoArgs) (any, error) {
		format, data, name, curve := a.string(0), a.bytes(1), a.string(2), a.string(3)
		if format == "jwk" {
			data = []byte(a.string(1))
			a.err = nil
		}
		return importKey(format, data, name[0] == 'R', curveNamed(curve))
	})
	add("keyInfo", 2, func(a *cryptoArgs) (any, error) {
		k, err := parseKey(a.string(0), a.bytes(1))
		if err != nil {
			return nil, err
		}
		info := map[string]any{}
		switch k := publicOf(k).(type) {
		case *rsa.PublicKey:
			info["modulusLength"] = k.N.BitLen()
			info["publicExponent"] = b64(big.NewInt(int64(k.E)).Bytes())
		case *ecdsa.PublicKey:
			info["namedCurve"] = k.Curve.Params().Name
		}
		b, err := json.Marshal(info)
		return string(b), err
	})
	add("keyExport", 3, func(a *cryptoArgs) (any, error) {
		format, kind, der := a.string(0), a.string(1), a.bytes(2)
		return exportKey(format, kind, der)
	})
	add("sign", 5, func(a *cryptoArgs) (any, error) {
		name, newHash, id := a.string(0), (func() hash.Hash)(nil), crypto.Hash(0)
		newHash, id = hashNamed(a.string(1))
		key, err := parseKey("private", a.bytes(2))
		if err != nil {
			return nil, err
		}
		h := newHash()
		h.Write(a.bytes(3))
		sum := h.Sum(nil)
		switch k := key.(type) {
		case *rsa.PrivateKey:
			var out []byte
			if name == "RSA-PSS" {
				salt := a.int(4)
				if salt == 0 {
					return nil, &idl.DOMException{Name: "NotSupportedError", Message: "a salt of no length is not supported"}
				}
				out, err = rsa.SignPSS(rand.Reader, k, id, sum, &rsa.PSSOptions{SaltLength: salt})
			} else {
				out, err = rsa.SignPKCS1v15(nil, k, id, sum)
			}
			if err != nil {
				return nil, errOperation
			}
			return out, nil
		case *ecdsa.PrivateKey:
			r, s, err := ecdsa.Sign(rand.Reader, k, sum)
			if err != nil {
				return nil, errOperation
			}
			size := (k.Curve.Params().BitSize + 7) / 8
			out := make([]byte, 2*size)
			r.FillBytes(out[:size])
			s.FillBytes(out[size:])
			return out, nil
		}
		return nil, errOperation
	})
	add("verify", 6, func(a *cryptoArgs) (any, error) {
		name := a.string(0)
		newHash, id := hashNamed(a.string(1))
		key, err := parseKey("public", a.bytes(2))
		if err != nil {
			return nil, err
		}
		sig := a.bytes(3)
		h := newHash()
		h.Write(a.bytes(4))
		sum := h.Sum(nil)
		switch k := key.(type) {
		case *rsa.PublicKey:
			if name == "RSA-PSS" {
				salt := a.int(5)
				return salt > 0 && rsa.VerifyPSS(k, id, sum, sig, &rsa.PSSOptions{SaltLength: salt}) == nil, nil
			}
			return rsa.VerifyPKCS1v15(k, id, sum, sig) == nil, nil
		case *ecdsa.PublicKey:
			size := (k.Curve.Params().BitSize + 7) / 8
			return len(sig) == 2*size && ecdsa.Verify(k, sum, new(big.Int).SetBytes(sig[:size]), new(big.Int).SetBytes(sig[size:])), nil
		}
		return nil, errOperation
	})
	add("oaep", 5, func(a *cryptoArgs) (any, error) {
		encrypt := a.bool(0)
		newHash, _ := hashNamed(a.string(1))
		kind := "private"
		if encrypt {
			kind = "public"
		}
		key, err := parseKey(kind, a.bytes(2))
		if err != nil {
			return nil, err
		}
		var out []byte
		switch k := key.(type) {
		case *rsa.PublicKey:
			out, err = rsa.EncryptOAEP(newHash(), rand.Reader, k, a.bytes(3), a.bytes(4))
		case *rsa.PrivateKey:
			out, err = rsa.DecryptOAEP(newHash(), nil, k, a.bytes(3), a.bytes(4))
		default:
			err = errOperation
		}
		if err != nil {
			return nil, errOperation
		}
		return out, nil
	})
	add("ecdh", 2, func(a *cryptoArgs) (any, error) {
		mine, err := parseKey("private", a.bytes(0))
		if err != nil {
			return nil, err
		}
		theirs, err := parseKey("public", a.bytes(1))
		if err != nil {
			return nil, err
		}
		p, ok := mine.(*ecdsa.PrivateKey)
		q, ok2 := theirs.(*ecdsa.PublicKey)
		if !ok || !ok2 {
			return nil, errOperation
		}
		var x *ecdh.PrivateKey
		var y *ecdh.PublicKey
		if x, err = p.ECDH(); err == nil {
			if y, err = q.ECDH(); err == nil {
				return x.ECDH(y)
			}
		}
		return nil, errOperation
	})
}

func validGCMTagSize(size int) bool {
	return size == 4 || size == 8 || size >= 12 && size <= 16
}

func aesGCMSeal(block cipher.Block, nonce, plain, aad []byte, tagSize int) []byte {
	h := [aes.BlockSize]byte{}
	block.Encrypt(h[:], h[:])
	j0 := gcmJ0(h, nonce)
	ciphertext := gcmCrypt(block, j0, plain)
	tag := gcmTag(block, h, j0, aad, ciphertext)
	out := make([]byte, len(ciphertext)+tagSize)
	copy(out, ciphertext)
	copy(out[len(ciphertext):], tag[:tagSize])
	return out
}

func aesGCMOpen(block cipher.Block, nonce, sealed, aad []byte, tagSize int) ([]byte, bool) {
	if len(sealed) < tagSize {
		return nil, false
	}
	ciphertext, given := sealed[:len(sealed)-tagSize], sealed[len(sealed)-tagSize:]
	h := [aes.BlockSize]byte{}
	block.Encrypt(h[:], h[:])
	j0 := gcmJ0(h, nonce)
	tag := gcmTag(block, h, j0, aad, ciphertext)
	if subtle.ConstantTimeCompare(tag[:tagSize], given) != 1 {
		return nil, false
	}
	return gcmCrypt(block, j0, ciphertext), true
}

func gcmJ0(h [aes.BlockSize]byte, nonce []byte) [aes.BlockSize]byte {
	if len(nonce) == 12 {
		var j0 [aes.BlockSize]byte
		copy(j0[:12], nonce)
		j0[15] = 1
		return j0
	}
	return ghash(h, nil, nonce)
}

func gcmTag(block cipher.Block, h, j0 [aes.BlockSize]byte, aad, ciphertext []byte) [aes.BlockSize]byte {
	x := ghash(h, aad, ciphertext)
	var mask [aes.BlockSize]byte
	block.Encrypt(mask[:], j0[:])
	for i := range x {
		x[i] ^= mask[i]
	}
	return x
}

func gcmCrypt(block cipher.Block, j0 [aes.BlockSize]byte, input []byte) []byte {
	out := make([]byte, len(input))
	counter := j0
	var stream [aes.BlockSize]byte
	for off := 0; off < len(input); off += aes.BlockSize {
		incrementGCMCounter(&counter)
		block.Encrypt(stream[:], counter[:])
		end := min(off+aes.BlockSize, len(input))
		for i := off; i < end; i++ {
			out[i] = input[i] ^ stream[i-off]
		}
	}
	return out
}

func incrementGCMCounter(counter *[aes.BlockSize]byte) {
	for i := 15; i >= 12; i-- {
		counter[i]++
		if counter[i] != 0 {
			break
		}
	}
}

func ghash(h [aes.BlockSize]byte, aad, ciphertext []byte) [aes.BlockSize]byte {
	var y [aes.BlockSize]byte
	ghashBytes(&y, h, aad)
	ghashBytes(&y, h, ciphertext)
	var lengths [aes.BlockSize]byte
	binary.BigEndian.PutUint64(lengths[:8], uint64(len(aad))*8)
	binary.BigEndian.PutUint64(lengths[8:], uint64(len(ciphertext))*8)
	ghashBlock(&y, h, lengths[:])
	return y
}

func ghashBytes(y *[aes.BlockSize]byte, h [aes.BlockSize]byte, data []byte) {
	for len(data) >= aes.BlockSize {
		ghashBlock(y, h, data[:aes.BlockSize])
		data = data[aes.BlockSize:]
	}
	if len(data) != 0 {
		var last [aes.BlockSize]byte
		copy(last[:], data)
		ghashBlock(y, h, last[:])
	}
}

func ghashBlock(y *[aes.BlockSize]byte, h [aes.BlockSize]byte, data []byte) {
	var x [aes.BlockSize]byte
	for i := range x {
		x[i] = y[i] ^ data[i]
	}
	var z, v [aes.BlockSize]byte
	v = h
	for i := range 128 {
		mask := byte(0) - ((x[i/8] >> uint(7-i%8)) & 1)
		for j := range z {
			z[j] ^= v[j] & mask
		}
		lsb := v[15] & 1
		for j := 15; j >= 0; j-- {
			v[j] >>= 1
			if j > 0 {
				v[j] |= v[j-1] << 7
			}
		}
		v[0] ^= 0xe1 & (byte(0) - lsb)
	}
	*y = z
}

var aesKWInitial = [8]byte{0xa6, 0xa6, 0xa6, 0xa6, 0xa6, 0xa6, 0xa6, 0xa6}

func aesKeyWrap(block cipher.Block, plain []byte) []byte {
	n := len(plain) / 8
	r := append([]byte(nil), plain...)
	a := aesKWInitial
	var b [aes.BlockSize]byte
	for j := uint64(0); j < 6; j++ {
		for i := 0; i < n; i++ {
			copy(b[:8], a[:])
			copy(b[8:], r[i*8:i*8+8])
			block.Encrypt(b[:], b[:])
			t := uint64(n)*j + uint64(i+1)
			for k := range 8 {
				a[k] = b[k] ^ byte(t>>uint(56-8*k))
			}
			copy(r[i*8:i*8+8], b[8:])
		}
	}
	out := make([]byte, 8+len(r))
	copy(out, a[:])
	copy(out[8:], r)
	return out
}

func aesKeyUnwrap(block cipher.Block, wrapped []byte) ([]byte, bool) {
	if len(wrapped) < 24 || len(wrapped)%8 != 0 {
		return nil, false
	}
	n := len(wrapped)/8 - 1
	a := [8]byte{}
	copy(a[:], wrapped[:8])
	r := append([]byte(nil), wrapped[8:]...)
	var b [aes.BlockSize]byte
	for j := uint64(6); j > 0; j-- {
		for i := n - 1; i >= 0; i-- {
			t := uint64(n)*(j-1) + uint64(i+1)
			for k := range 8 {
				b[k] = a[k] ^ byte(t>>uint(56-8*k))
			}
			copy(b[8:], r[i*8:i*8+8])
			block.Decrypt(b[:], b[:])
			copy(a[:], b[:8])
			copy(r[i*8:i*8+8], b[8:])
		}
	}
	return r, subtle.ConstantTimeCompare(a[:], aesKWInitial[:]) == 1
}

func cryptoValue(rl *js.Realm, v any) (js.Value, error) {
	switch v := v.(type) {
	case []byte:
		return newBytes(rl, v)
	case bool:
		return js.Bool(v), nil
	case int:
		return js.Number(float64(v)), nil
	case string:
		return rl.NewString(v)
	case [][]byte:
		var out []js.Value
		for _, b := range v {
			x, err := newBytes(rl, b)
			if err != nil {
				return js.Undefined, err
			}
			out = append(out, x)
		}
		return rl.NewArray(out...)
	case keyData:
		kind, err := rl.NewString(v.kind)
		if err != nil {
			return js.Undefined, err
		}
		der, err := newBytes(rl, v.der)
		if err != nil {
			return js.Undefined, err
		}
		return rl.NewArray(kind, der)
	}
	return js.Undefined, nil
}

// pbkdf2 is PBKDF2 that stops with its context.
func pbkdf2(ctx context.Context, mac hash.Hash, salt []byte, iterations, size int) ([]byte, error) {
	var out []byte
	steps := 0
	for i := uint32(1); len(out) < size; i++ {
		mac.Reset()
		mac.Write(salt)
		mac.Write(binary.BigEndian.AppendUint32(nil, i))
		u := mac.Sum(nil)
		t := append([]byte{}, u...)
		for range iterations - 1 {
			if steps++; steps%1000 == 0 && ctx.Err() != nil {
				return nil, js.ErrInterrupted
			}
			mac.Reset()
			mac.Write(u)
			u = mac.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:size], nil
}

func curveNamed(name string) elliptic.Curve {
	switch name {
	case "P-256":
		return elliptic.P256()
	case "P-384":
		return elliptic.P384()
	case "P-521":
		return elliptic.P521()
	}
	return nil
}

// parseKey reads a private key in PKCS #8 or a public one in SPKI.
func parseKey(kind string, der []byte) (any, error) {
	var k any
	var err error
	if kind == "private" {
		k, err = x509.ParsePKCS8PrivateKey(der)
	} else {
		k, err = x509.ParsePKIXPublicKey(der)
	}
	if err != nil {
		return nil, errData
	}
	switch p := publicOf(k).(type) {
	case *rsa.PublicKey:
		if p.N.BitLen() > maxRSA {
			return nil, errData
		}
	case *ecdsa.PublicKey:
	default:
		return nil, errData
	}
	return k, nil
}

func publicOf(k any) any {
	switch k := k.(type) {
	case *rsa.PrivateKey:
		return &k.PublicKey
	case *ecdsa.PrivateKey:
		return &k.PublicKey
	}
	return k
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

type keyData struct {
	kind string
	der  []byte
}

type jwk struct {
	Kty string `json:"kty,omitempty"`
	Crv string `json:"crv,omitempty"`
	N   string `json:"n,omitempty"`
	E   string `json:"e,omitempty"`
	D   string `json:"d,omitempty"`
	P   string `json:"p,omitempty"`
	Q   string `json:"q,omitempty"`
	Dp  string `json:"dp,omitempty"`
	Dq  string `json:"dq,omitempty"`
	Qi  string `json:"qi,omitempty"`
	X   string `json:"x,omitempty"`
	Y   string `json:"y,omitempty"`
}

// importKey gives a key of any format as PKCS #8 or SPKI.
func importKey(format string, data []byte, isRSA bool, curve elliptic.Curve) (any, error) {
	var key any
	kind := "public"
	var err error
	switch format {
	case "spki":
		key, err = parseKey("public", data)
	case "pkcs8":
		kind = "private"
		key, err = parseKey("private", data)
	case "raw":
		if isRSA || curve == nil {
			return nil, &idl.DOMException{Name: "NotSupportedError", Message: "the format is not supported"}
		}
		key, err = ecdsa.ParseUncompressedPublicKey(curve, data)
	case "jwk":
		var j jwk
		if json.Unmarshal(data, &j) != nil {
			return nil, errData
		}
		num := func(s string) *big.Int {
			b, e := base64.RawURLEncoding.DecodeString(s)
			if e != nil || len(b) == 0 || len(b) > maxRSA/8 {
				err = errData
			}
			return new(big.Int).SetBytes(b)
		}
		if j.D != "" {
			kind = "private"
		}
		if isRSA {
			pub := rsa.PublicKey{N: num(j.N)}
			e := num(j.E)
			if err != nil || !e.IsInt64() || e.Int64() > 1<<31-1 || pub.N.BitLen() > maxRSA {
				return nil, errData
			}
			pub.E = int(e.Int64())
			if j.D == "" {
				key = &pub
				break
			}
			k := &rsa.PrivateKey{PublicKey: pub, D: num(j.D), Primes: []*big.Int{num(j.P), num(j.Q)}}
			if err != nil || k.Validate() != nil {
				return nil, errData
			}
			k.Precompute()
			key = k
			break
		}
		if curve == nil {
			return nil, errData
		}
		size := (curve.Params().BitSize + 7) / 8
		x, y := num(j.X), num(j.Y)
		if err != nil || x.BitLen() > size*8 || y.BitLen() > size*8 {
			return nil, errData
		}
		point := make([]byte, 1+2*size)
		point[0] = 4
		x.FillBytes(point[1 : 1+size])
		y.FillBytes(point[1+size:])
		pub, perr := ecdsa.ParseUncompressedPublicKey(curve, point)
		if perr != nil {
			return nil, errData
		}
		key = pub
		if j.D != "" {
			d, derr := base64.RawURLEncoding.DecodeString(j.D)
			k, perr := ecdsa.ParseRawPrivateKey(curve, d)
			if derr != nil || perr != nil || !k.PublicKey.Equal(pub) {
				return nil, errData
			}
			key = k
		}
	default:
		return nil, errData
	}
	if err != nil {
		return nil, errData
	}
	switch publicOf(key).(type) {
	case *rsa.PublicKey:
		if !isRSA {
			return nil, errData
		}
	case *ecdsa.PublicKey:
		if isRSA {
			return nil, errData
		}
	}
	var der []byte
	if kind == "private" {
		der, err = x509.MarshalPKCS8PrivateKey(key)
	} else {
		der, err = x509.MarshalPKIXPublicKey(key)
	}
	if err != nil {
		return nil, errData
	}
	return keyData{kind, der}, nil
}

func exportKey(format, kind string, der []byte) (any, error) {
	key, err := parseKey(kind, der)
	if err != nil {
		return nil, err
	}
	wrong := &idl.DOMException{Name: "InvalidAccessError", Message: "the key has no such format"}
	switch format {
	case "spki":
		if kind != "public" {
			return nil, wrong
		}
		return der, nil
	case "pkcs8":
		if kind != "private" {
			return nil, wrong
		}
		return der, nil
	case "raw":
		k, ok := key.(*ecdsa.PublicKey)
		if !ok {
			return nil, wrong
		}
		return k.Bytes()
	case "jwk":
		var j jwk
		switch k := publicOf(key).(type) {
		case *rsa.PublicKey:
			j = jwk{Kty: "RSA", N: b64(k.N.Bytes()), E: b64(big.NewInt(int64(k.E)).Bytes())}
			if p, ok := key.(*rsa.PrivateKey); ok {
				p.Precompute()
				c := p.Precomputed
				j.D, j.P, j.Q = b64(p.D.Bytes()), b64(p.Primes[0].Bytes()), b64(p.Primes[1].Bytes())
				j.Dp, j.Dq, j.Qi = b64(c.Dp.Bytes()), b64(c.Dq.Bytes()), b64(c.Qinv.Bytes())
			}
		case *ecdsa.PublicKey:
			point, err := k.Bytes()
			if err != nil {
				return nil, errOperation
			}
			size := len(point) / 2
			j = jwk{Kty: "EC", Crv: k.Curve.Params().Name, X: b64(point[1 : 1+size]), Y: b64(point[1+size:])}
			if p, ok := key.(*ecdsa.PrivateKey); ok {
				d, err := p.Bytes()
				if err != nil {
					return nil, errOperation
				}
				j.D = b64(d)
			}
		}
		b, err := json.Marshal(j)
		return string(b), err
	}
	return nil, wrong
}
