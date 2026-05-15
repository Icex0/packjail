package proxy

import (
	"encoding/binary"
	"errors"
	"io"
)

// extractSNI reads a TLS ClientHello from r without consuming more
// bytes than the record contains, parses it, and returns the SNI
// hostname.
//
// Returns the original record bytes so the caller can re-emit them to
// the upstream once a forward decision is made.
//
// We intentionally implement this by hand rather than using
// crypto/tls — Go's tls package does not expose ClientHello parsing
// without performing a handshake, and we are not terminating TLS.
func extractSNI(r io.Reader) (sni string, record []byte, err error) {
	// TLS record header: type(1) + version(2) + length(2) = 5 bytes.
	hdr := make([]byte, 5)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return "", nil, err
	}
	if hdr[0] != 0x16 { // 0x16 = handshake
		return "", nil, errors.New("not a TLS handshake record")
	}
	recordLen := int(binary.BigEndian.Uint16(hdr[3:5]))
	if recordLen < 4 || recordLen > 1<<14 {
		return "", nil, errors.New("invalid TLS record length")
	}
	body := make([]byte, recordLen)
	if _, err := io.ReadFull(r, body); err != nil {
		return "", nil, err
	}
	full := append(hdr, body...)

	host, err := parseClientHello(body)
	if err != nil {
		return "", full, err
	}
	return host, full, nil
}

// parseClientHello walks the ClientHello body (after the 5-byte
// record header) and returns the server_name extension value, if any.
//
// Layout (RFC 5246 §7.4.1.2):
//
//	HandshakeType   = 1 byte (must be 0x01 = ClientHello)
//	Length          = 3 bytes
//	ProtocolVersion = 2 bytes
//	Random          = 32 bytes
//	SessionID       = 1 byte len + N
//	CipherSuites    = 2 byte len + N
//	CompressionMethods = 1 byte len + N
//	Extensions      = 2 byte len + N
func parseClientHello(b []byte) (string, error) {
	r := bytesReader(b)

	t, err := r.u8()
	if err != nil {
		return "", err
	}
	if t != 0x01 {
		return "", errors.New("not a ClientHello")
	}
	if _, err := r.bytes(3); err != nil { // length
		return "", err
	}
	if _, err := r.bytes(2); err != nil { // version
		return "", err
	}
	if _, err := r.bytes(32); err != nil { // random
		return "", err
	}

	// SessionID
	sidLen, err := r.u8()
	if err != nil {
		return "", err
	}
	if _, err := r.bytes(int(sidLen)); err != nil {
		return "", err
	}

	// CipherSuites
	csLen, err := r.u16()
	if err != nil {
		return "", err
	}
	if _, err := r.bytes(int(csLen)); err != nil {
		return "", err
	}

	// CompressionMethods
	cmLen, err := r.u8()
	if err != nil {
		return "", err
	}
	if _, err := r.bytes(int(cmLen)); err != nil {
		return "", err
	}

	// Extensions
	if r.eof() {
		return "", errors.New("ClientHello has no extensions")
	}
	extTotal, err := r.u16()
	if err != nil {
		return "", err
	}
	ext, err := r.bytes(int(extTotal))
	if err != nil {
		return "", err
	}
	er := bytesReader(ext)
	for !er.eof() {
		etype, err := er.u16()
		if err != nil {
			return "", err
		}
		elen, err := er.u16()
		if err != nil {
			return "", err
		}
		edata, err := er.bytes(int(elen))
		if err != nil {
			return "", err
		}
		if etype != 0x0000 { // server_name
			continue
		}
		sr := bytesReader(edata)
		// ServerNameList length
		if _, err := sr.u16(); err != nil {
			return "", err
		}
		for !sr.eof() {
			nameType, err := sr.u8()
			if err != nil {
				return "", err
			}
			nameLen, err := sr.u16()
			if err != nil {
				return "", err
			}
			name, err := sr.bytes(int(nameLen))
			if err != nil {
				return "", err
			}
			if nameType == 0x00 { // host_name
				return string(name), nil
			}
		}
	}
	return "", errors.New("no server_name extension")
}

// Tiny cursor over a byte slice. Avoids pulling in a third-party
// codec library for ~150 lines of TLS parsing.
type bytesReader []byte

func (r *bytesReader) u8() (uint8, error) {
	if len(*r) < 1 {
		return 0, io.ErrUnexpectedEOF
	}
	v := (*r)[0]
	*r = (*r)[1:]
	return v, nil
}

func (r *bytesReader) u16() (uint16, error) {
	if len(*r) < 2 {
		return 0, io.ErrUnexpectedEOF
	}
	v := binary.BigEndian.Uint16(*r)
	*r = (*r)[2:]
	return v, nil
}

func (r *bytesReader) bytes(n int) ([]byte, error) {
	if n < 0 || len(*r) < n {
		return nil, io.ErrUnexpectedEOF
	}
	v := (*r)[:n]
	*r = (*r)[n:]
	return v, nil
}

func (r *bytesReader) eof() bool { return len(*r) == 0 }
