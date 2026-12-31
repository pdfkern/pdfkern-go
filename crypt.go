package pdfkern

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rc4"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
)

// Permission is what a reader may do with a protected document that was opened without the owner password.
// Join permissions with |.
type Permission uint32

// The permissions of a protected document. A PDF viewer may ignore them.
const (
	PermPrint       Permission = 1 << 2  // print
	PermModify      Permission = 1 << 3  // change the pages
	PermCopy        Permission = 1 << 4  // copy text and pictures
	PermAnnotate    Permission = 1 << 5  // add notes
	PermFillForms   Permission = 1 << 8  // fill in forms; not with RC4
	PermAssemble    Permission = 1 << 10 // insert, turn and remove pages; not with RC4
	PermPrintInFull Permission = 1 << 11 // print in full quality; not with RC4
)

// Cipher is how a protected document is encrypted.
type Cipher int

const (
	// AES256 is the encryption of PDF 2.0. Viewers from about 2010 open it.
	AES256 Cipher = iota
	// RC4 is the 40-bit encryption of the first PDF versions. It is easy to break: use it only to match files that
	// another program makes.
	RC4
)

// Protection is how a document is encrypted.
type Protection struct {
	// UserPassword opens the document. Without one everybody can open it, with the given permissions.
	UserPassword string
	// OwnerPassword opens the document with all permissions. Empty makes a random one.
	OwnerPassword string
	// Permissions is what a reader may do. Zero allows only to read.
	Permissions Permission
	// Cipher is AES256 unless set.
	Cipher Cipher
}

// sealer encrypts the objects of a document.
type sealer struct {
	key  []byte
	rc4  bool
	dict dict // the Encrypt dictionary
}

func random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b) // never fails since Go 1.24
	return b
}

func newSealer(p Protection, id []byte) *sealer {
	owner := []byte(p.OwnerPassword)
	if len(owner) == 0 {
		owner = random(32)
	}
	if p.Cipher == RC4 {
		return newRC4(p, owner, id)
	}
	return newAES(p, owner)
}

var passwordFill = []byte("\x28\xBF\x4E\x5E\x4E\x75\x8A\x41\x64\x00\x4E\x56\xFF\xFA\x01\x08\x2E\x2E\x00\xB6\xD0\x68\x3E\x80\x2F\x0C\xA9\xFE\x64\x53\x69\x7A")

func rc4Of(key, data []byte) []byte {
	c, err := rc4.NewCipher(key)
	if err != nil {
		panic(err) // the keys of this file have a valid length
	}
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	return out
}

// oldPassword is a password as PDF 1 has it: one byte for each character of Western Europe.
func oldPassword(s []byte) []byte {
	var out []byte
	for _, r := range string(s) {
		if r > 0xFF {
			return s
		}
		out = append(out, byte(r))
	}
	return out
}

func newRC4(p Protection, owner, id []byte) *sealer {
	owner, user := oldPassword(owner), oldPassword([]byte(p.UserPassword))
	fill := func(password []byte) []byte { return append(append([]byte{}, password...), passwordFill...)[:32] }
	perms := uint32(p.Permissions)&0x3C | 0xFFFFFFC0
	ownerKey := md5.Sum(fill(owner))
	o := rc4Of(ownerKey[:5], fill(user))
	h := md5.New()
	h.Write(fill(user))
	h.Write(o)
	h.Write(binary.LittleEndian.AppendUint32(nil, perms))
	h.Write(id)
	key := h.Sum(nil)[:5]
	return &sealer{key: key, rc4: true, dict: dict{
		"Filter": name("Standard"), "V": 1, "R": 2, "P": int(int32(perms)), "O": str(o), "U": str(rc4Of(key, passwordFill)),
	}}
}

func cbc(key, iv, data []byte) []byte {
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err) // the keys of this file have a valid length
	}
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, data)
	return out
}

// hash256 is algorithm 2.B of PDF 2.0. u is the U value for an owner password, else empty.
func hash256(password, salt, u []byte) []byte {
	first := sha256.Sum256(append(append(append([]byte{}, password...), salt...), u...))
	k := first[:]
	for round := 0; ; round++ {
		one := append(append(append([]byte{}, password...), k...), u...)
		all := make([]byte, 0, 64*len(one))
		for range 64 {
			all = append(all, one...)
		}
		e := cbc(k[:16], k[16:32], all)
		sum := 0
		for _, c := range e[:16] {
			sum += int(c)
		}
		switch sum % 3 {
		case 0:
			h := sha256.Sum256(e)
			k = h[:]
		case 1:
			h := sha512.Sum384(e)
			k = h[:]
		case 2:
			h := sha512.Sum512(e)
			k = h[:]
		}
		if round >= 63 && int(e[len(e)-1]) <= round-31 {
			return k[:32]
		}
	}
}

func newAES(p Protection, owner []byte) *sealer {
	key, zero := random(32), make([]byte, 16)
	user := []byte(p.UserPassword)
	user, owner = user[:min(len(user), 127)], owner[:min(len(owner), 127)]
	entry := func(password, u []byte) (check, wrapped []byte) {
		salts := random(16)
		check = append(hash256(password, salts[:8], u), salts...)
		return check, cbc(hash256(password, salts[8:], u), zero, key)
	}
	u, ue := entry(user, nil)
	o, oe := entry(owner, u)
	// Reading the text aloud is always allowed, as PDF 2.0 wants.
	perms := uint32(p.Permissions)&0xD3C | 0xFFFFF2C0
	block := binary.LittleEndian.AppendUint32(nil, perms)
	block = append(block, "\xFF\xFF\xFF\xFFTadb"...)
	block = append(block, random(4)...)
	return &sealer{key: key, dict: dict{
		"Filter": name("Standard"), "V": 5, "R": 6, "Length": 256, "P": int(int32(perms)),
		"U": str(u), "UE": str(ue), "O": str(o), "OE": str(oe),
		"Perms": str(cbc(key, zero, block)), // one block: CBC with a zero vector is ECB
		"CF":    dict{"StdCF": dict{"CFM": name("AESV3"), "AuthEvent": name("DocOpen"), "Length": 32}},
		"StmF":  name("StdCF"), "StrF": name("StdCF"),
	}}
}

// seal encrypts a string or a stream of object n.
func (s *sealer) seal(n int, data []byte) []byte {
	if s.rc4 {
		h := md5.Sum(append(append([]byte{}, s.key...), byte(n), byte(n>>8), byte(n>>16), 0, 0))
		return rc4Of(h[:10], data)
	}
	pad := 16 - len(data)%16
	padded := make([]byte, len(data)+pad)
	copy(padded, data)
	for i := len(data); i < len(padded); i++ {
		padded[i] = byte(pad)
	}
	iv := random(16)
	return append(iv, cbc(s.key, iv, padded)...)
}
