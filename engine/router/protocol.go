package router

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
)

const (
	pgSSLRequestCode uint32 = 80877103 // 0x04d2162f
	pgProtoV3Code    uint32 = 196608   // 3 << 16 | 0
	maxPGStartupLen         = 16384    // 16 KiB bound against memory exhaustion DoS
)

type pgInitialKind int

const (
	pgKindUnknown pgInitialKind = iota
	pgKindSSLRequest
	pgKindDirectTLS
	pgKindStartup
)

type pgInitial struct {
	kind     pgInitialKind
	raw      []byte
	database string
	user     string
}

// ParsePGStartupParams parses PostgreSQL v3 StartupMessage key/value pairs after the 8-byte header.
func ParsePGStartupParams(payload []byte) (database, user string) {
	parts := bytes.Split(payload, []byte{0})
	for i := 0; i+1 < len(parts); i += 2 {
		key := string(parts[i])
		if key == "" {
			break
		}
		val := string(parts[i+1])
		switch key {
		case "database":
			database = val
		case "user":
			user = val
		}
	}
	if database == "" {
		database = user
	}
	return strings.TrimSpace(database), strings.TrimSpace(user)
}

// ReadPGInitial inspects the first frame of a PostgreSQL TCP connection to distinguish:
// - SSLRequest (0x00000008 0x04d2162f)
// - Direct TLS ClientHello (PostgreSQL 17+, first byte 0x16)
// - Plaintext v3 StartupMessage (buffering exact bytes for replay)
func ReadPGInitial(conn net.Conn) (pgInitial, error) {
	first := make([]byte, 1)
	if _, err := io.ReadFull(conn, first); err != nil {
		return pgInitial{}, err
	}
	if first[0] == 0x16 {
		return pgInitial{kind: pgKindDirectTLS, raw: first}, nil
	}
	rest := make([]byte, 7)
	if _, err := io.ReadFull(conn, rest); err != nil {
		return pgInitial{}, err
	}
	hdr := append(first, rest...)
	msgLen := int(binary.BigEndian.Uint32(hdr[0:4]))
	code := binary.BigEndian.Uint32(hdr[4:8])

	if msgLen == 8 && code == pgSSLRequestCode {
		return pgInitial{kind: pgKindSSLRequest, raw: hdr}, nil
	}
	if code == pgProtoV3Code && msgLen >= 8 && msgLen <= maxPGStartupLen {
		remLen := msgLen - 8
		payload := make([]byte, remLen)
		if remLen > 0 {
			if _, err := io.ReadFull(conn, payload); err != nil {
				return pgInitial{}, err
			}
		}
		full := append(hdr, payload...)
		db, usr := ParsePGStartupParams(payload)
		return pgInitial{
			kind:     pgKindStartup,
			raw:      full,
			database: db,
			user:     usr,
		}, nil
	}
	return pgInitial{}, errors.New("unsupported initial PostgreSQL packet")
}

// prefixConn replays buffered prefix bytes before reading from the underlying net.Conn.
type prefixConn struct {
	net.Conn
	buf []byte
}

func (p *prefixConn) Read(b []byte) (int, error) {
	if len(p.buf) > 0 {
		n := copy(b, p.buf)
		p.buf = p.buf[n:]
		return n, nil
	}
	return p.Conn.Read(b)
}

type closeWriter interface {
	CloseWrite() error
}

// PipeBidirectional proxies bytes between two connections cleanly until both sides close.
func PipeBidirectional(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	cp := func(dst, src net.Conn) {
		defer wg.Done()
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(closeWriter); ok {
			_ = cw.CloseWrite()
		}
	}
	go cp(a, b)
	go cp(b, a)
	wg.Wait()
}
