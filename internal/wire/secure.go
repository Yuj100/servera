package wire

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/coder/websocket"
)

// How an agent and its control plane know each other before either says anything (ADR 0117). Both
// know the hash of the node's token: the control plane keeps it, the agent makes it. Each sends a
// fresh X25519 key signed with that hash, in a header of the WebSocket's request and answer, and
// everything after is sealed with keys made from the exchange. So the agent hears only a control
// plane that has its node, nobody between them can read or add a message, and the token itself,
// which the hash does not give away, goes to the control plane sealed (protocol.Hello.Token).

// HandshakeHeader carries both halves of the handshake. A control plane that knows the handshake
// also sets it, to HandshakeVersion alone, on an answer that refuses the node.
const HandshakeHeader = "Servera-Handshake"

// HandshakeVersion begins every value of HandshakeHeader.
const HandshakeVersion = "v1"

// ErrUnproven: the other side does not know the node's token.
var ErrUnproven = errors.New("it did not prove that it is this server's control plane")

// NodeKey is what both sides know of a node's token: its hash, as the control plane stores it.
func NodeKey(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// DownloadToken is what an agent shows for the files of its builds and functions instead of its
// token. It is good for nothing else.
func DownloadToken(nodeKey []byte) string {
	return hex.EncodeToString(sign(nodeKey, "servera downloads"))
}

func sign(key []byte, parts ...string) []byte {
	m := hmac.New(sha256.New, key)
	for _, p := range parts {
		_ = binary.Write(m, binary.BigEndian, uint32(len(p)))
		m.Write([]byte(p))
	}
	return m.Sum(nil)
}

const (
	agentHalf  = "servera agent v1"
	serverHalf = "servera control plane v1"
)

// Handshake is the agent's side: Offer goes out with the request, Accept checks the answer.
type Handshake struct {
	key  []byte
	priv *ecdh.PrivateKey
}

func NewHandshake(nodeKey []byte) (*Handshake, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &Handshake{key: nodeKey, priv: priv}, nil
}

// Offer is the request's HandshakeHeader.
func (h *Handshake) Offer() string {
	pub := h.priv.PublicKey().Bytes()
	return halfOf(pub, sign(h.key, agentHalf, string(pub)))
}

// Accept checks the control plane's half and gives the keys of the connection.
func (h *Handshake) Accept(answer string) (*Keys, error) {
	theirs, proof, ok := parseHalf(answer)
	ours := h.priv.PublicKey().Bytes()
	if !ok || !hmac.Equal(proof, sign(h.key, serverHalf, string(ours), string(theirs))) {
		return nil, ErrUnproven
	}
	return makeKeys(h.key, h.priv, theirs, ours, theirs, true)
}

// Offered is what an agent sent, read by the control plane.
type Offered struct{ pub, proof []byte }

// ParseOffer reads a request's HandshakeHeader.
func ParseOffer(v string) (Offered, bool) {
	pub, proof, ok := parseHalf(v)
	return Offered{pub, proof}, ok
}

// From reports whether the node with this key sent the offer.
func (o Offered) From(nodeKey []byte) bool {
	return hmac.Equal(o.proof, sign(nodeKey, agentHalf, string(o.pub)))
}

// Answer is the control plane's side: the answer's HandshakeHeader and the keys of the connection.
func (o Offered) Answer(nodeKey []byte) (string, *Keys, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", nil, err
	}
	ours := priv.PublicKey().Bytes()
	keys, err := makeKeys(nodeKey, priv, o.pub, o.pub, ours, false)
	if err != nil {
		return "", nil, err
	}
	return halfOf(ours, sign(nodeKey, serverHalf, string(o.pub), string(ours))), keys, nil
}

func halfOf(pub, proof []byte) string {
	b := base64.RawURLEncoding
	return HandshakeVersion + "." + b.EncodeToString(pub) + "." + b.EncodeToString(proof)
}

func parseHalf(v string) (pub, proof []byte, ok bool) {
	p := strings.Split(v, ".")
	if len(p) != 3 || p[0] != HandshakeVersion {
		return nil, nil, false
	}
	pub, err := base64.RawURLEncoding.DecodeString(p[1])
	if err != nil || len(pub) != 32 {
		return nil, nil, false
	}
	proof, err = base64.RawURLEncoding.DecodeString(p[2])
	return pub, proof, err == nil && len(proof) == sha256.Size
}

// Keys seal a connection, one for each direction.
type Keys struct{ send, recv cipher.AEAD }

func makeKeys(nodeKey []byte, priv *ecdh.PrivateKey, theirs, agentPub, serverPub []byte, agent bool) (*Keys, error) {
	pub, err := ecdh.X25519().NewPublicKey(theirs)
	if err != nil {
		return nil, err
	}
	shared, err := priv.ECDH(pub)
	if err != nil {
		return nil, err
	}
	raw, err := hkdf.Key(sha256.New, shared, nodeKey, "servera channel v1"+string(agentPub)+string(serverPub), 64)
	if err != nil {
		return nil, err
	}
	fromAgent, err := newAEAD(raw[:32])
	if err != nil {
		return nil, err
	}
	fromServer, err := newAEAD(raw[32:])
	if err != nil {
		return nil, err
	}
	if agent {
		return &Keys{send: fromAgent, recv: fromServer}, nil
	}
	return &Keys{send: fromServer, recv: fromAgent}, nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

// direction seals or opens the messages of one direction in order: each has its number as its
// nonce, so one that is left out, repeated or moved does not open.
type direction struct {
	aead cipher.AEAD
	n    uint64
}

func (d *direction) nonce() []byte {
	nonce := make([]byte, d.aead.NonceSize())
	binary.BigEndian.PutUint64(nonce[len(nonce)-8:], d.n)
	d.n++
	return nonce
}

func (d *direction) seal(plain []byte) []byte { return d.aead.Seal(nil, d.nonce(), plain, nil) }

func (d *direction) open(sealed []byte) ([]byte, error) {
	return d.aead.Open(sealed[:0], d.nonce(), sealed, nil)
}

// NewSealed is New for a connection whose two sides proved themselves.
func NewSealed(ws *websocket.Conn, k *Keys) *Conn {
	c := New(ws)
	ws.SetReadLimit(MaxMessageBytes + 64)
	c.out, c.in = &direction{aead: k.send}, &direction{aead: k.recv}
	return c
}

// Sealed reports whether the connection is.
func (c *Conn) Sealed() bool { return c.out != nil }

// SameToken reports whether token is the one the node key was made of.
func SameToken(nodeKey []byte, token string) bool {
	return token != "" && hmac.Equal(nodeKey, NodeKey(token))
}
