package basic_auth

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/sha512"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
)

// Nginx verifies $apr1$, {PLAIN}, {SHA} and {SSHA} itself and hands every
// other value to the crypt() of the C library it runs on:
//
//   - glibc and stock musl (the Debian and Alpine images) know $5$ and $6$.
//     Mainline glibc does not know bcrypt.
//   - The musl of OpenWrt is built without $2$, $5$ and $6$.
//   - The crypt() of macOS treats $6$ as a DES salt.
//   - On Windows Nginx has no crypt() and compares the stored value with the
//     password as plain text, so there a hash would itself be the password.
//
// SHA-512 crypt is therefore used on Linux and $apr1$, which works everywhere,
// where crypt() cannot be relied on. The unsalted or fast formats are never
// written. Bcrypt is not offered: it does not work on every glibc, and since
// the worker process computes the hash on every request, its cost would stall
// the other connections of that worker.
const (
	apr1Prefix   = "$apr1$"
	sha512Prefix = "$6$"

	saltLengthAPR1   = 8
	saltLengthSHA512 = 16

	// sha512Rounds is the default of crypt(), used when a hash names none.
	sha512Rounds = 5000

	// maxPasswordLength stays below the 256 bytes musl accepts for $6$.
	maxPasswordLength = 128
)

const cryptAlphabet = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// openWrtRelease exists on every OpenWrt system.
const openWrtRelease = "/etc/openwrt_release"

// defaultHashFormat returns the strongest format the Nginx managed here can
// verify. A system that cannot be asked gets the format that works everywhere.
func defaultHashFormat() string {
	if platform() != "linux" {
		return model.BasicAuthHashAPR1
	}
	// Every Linux has /etc, so its absence means that the system did not answer.
	if !statOnTarget("/etc") || statOnTarget(openWrtRelease) {
		return model.BasicAuthHashAPR1
	}
	return model.BasicAuthHashSHA512
}

// The system Nginx runs on, which is not the one Nginx UI runs on when Nginx is
// controlled over SSH or in another container. Tests replace them.
var (
	platform     = nginx.TargetGOOS
	statOnTarget = nginx.StatOnTarget
)

// resolveHashFormat turns the stored setting into a concrete format.
func resolveHashFormat(format string) (string, error) {
	switch format {
	case "", model.BasicAuthHashAuto:
		return defaultHashFormat(), nil
	case model.BasicAuthHashAPR1:
		return format, nil
	case model.BasicAuthHashSHA512:
		// Nginx for Windows would accept the hash itself as the password.
		if platform() == "windows" {
			return "", ErrHashFormatUnsupported
		}
		return format, nil
	default:
		return "", ErrHashFormatUnsupported
	}
}

func hashPassword(password, format string) (string, error) {
	resolved, err := resolveHashFormat(format)
	if err != nil {
		return "", err
	}
	if resolved == model.BasicAuthHashAPR1 {
		return apr1Crypt([]byte(password), randomSalt(saltLengthAPR1)), nil
	}
	return sha512Crypt([]byte(password), randomSalt(saltLengthSHA512)), nil
}

func randomSalt(length int) []byte {
	salt := make([]byte, length)
	// crypto/rand.Read never fails since Go 1.24.
	_, _ = rand.Read(salt)
	for i := range salt {
		salt[i] = cryptAlphabet[salt[i]&0x3f]
	}
	return salt
}

// appendCrypt64 appends the low bits of value, six at a time, lowest first.
func appendCrypt64(dst []byte, value uint32, chars int) []byte {
	for range chars {
		dst = append(dst, cryptAlphabet[value&0x3f])
		value >>= 6
	}
	return dst
}

// apr1Crypt implements the MD5 based algorithm of Apache's htpasswd.
func apr1Crypt(password, salt []byte) string {
	alternate := md5.New()
	alternate.Write(password)
	alternate.Write(salt)
	alternate.Write(password)
	mixin := alternate.Sum(nil)

	h := md5.New()
	h.Write(password)
	h.Write([]byte(apr1Prefix))
	h.Write(salt)
	h.Write(repeatTo(mixin, len(password)))
	for i := len(password); i > 0; i >>= 1 {
		if i&1 != 0 {
			h.Write([]byte{0})
		} else {
			h.Write(password[:1])
		}
	}
	sum := h.Sum(nil)

	for i := range 1000 {
		h.Reset()
		if i&1 != 0 {
			h.Write(password)
		} else {
			h.Write(sum)
		}
		if i%3 != 0 {
			h.Write(salt)
		}
		if i%7 != 0 {
			h.Write(password)
		}
		if i&1 != 0 {
			h.Write(sum)
		} else {
			h.Write(password)
		}
		sum = h.Sum(nil)
	}

	out := append([]byte(apr1Prefix), salt...)
	out = append(out, '$')
	for _, t := range [][3]int{{0, 6, 12}, {1, 7, 13}, {2, 8, 14}, {3, 9, 15}, {4, 10, 5}} {
		out = appendCrypt64(out, uint32(sum[t[0]])<<16|uint32(sum[t[1]])<<8|uint32(sum[t[2]]), 4)
	}
	return string(appendCrypt64(out, uint32(sum[11]), 2))
}

// sha512Crypt implements $6$ with the default number of rounds, as specified
// in https://www.akkadia.org/drepper/SHA-crypt.txt.
func sha512Crypt(password, salt []byte) string {
	alternate := sha512.New()
	alternate.Write(password)
	alternate.Write(salt)
	alternate.Write(password)
	mixin := alternate.Sum(nil)

	h := sha512.New()
	h.Write(password)
	h.Write(salt)
	h.Write(repeatTo(mixin, len(password)))
	for i := len(password); i > 0; i >>= 1 {
		if i&1 != 0 {
			h.Write(mixin)
		} else {
			h.Write(password)
		}
	}
	sum := h.Sum(nil)

	h.Reset()
	for range password {
		h.Write(password)
	}
	p := repeatTo(h.Sum(nil), len(password))

	h.Reset()
	for range 16 + int(sum[0]) {
		h.Write(salt)
	}
	s := repeatTo(h.Sum(nil), len(salt))

	for i := range sha512Rounds {
		h.Reset()
		if i&1 != 0 {
			h.Write(p)
		} else {
			h.Write(sum)
		}
		if i%3 != 0 {
			h.Write(s)
		}
		if i%7 != 0 {
			h.Write(p)
		}
		if i&1 != 0 {
			h.Write(sum)
		} else {
			h.Write(p)
		}
		sum = h.Sum(sum[:0])
	}

	out := append([]byte(sha512Prefix), salt...)
	out = append(out, '$')
	a, b, c := 0, 21, 42
	for range 21 {
		out = appendCrypt64(out, uint32(sum[a])<<16|uint32(sum[b])<<8|uint32(sum[c]), 4)
		a, b, c = b+1, c+1, a+1
	}
	return string(appendCrypt64(out, uint32(sum[63]), 2))
}

// repeatTo repeats block until it is length bytes long.
func repeatTo(block []byte, length int) []byte {
	out := make([]byte, 0, length+len(block))
	for len(out) < length {
		out = append(out, block...)
	}
	return out[:length]
}
