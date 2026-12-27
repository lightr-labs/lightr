package crypto

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	StreamMagic       = "LENC"
	StreamVersion     = byte(1)
	DefaultChunkSize  = 64 * 1024 // 64 KiB
	streamSaltSize    = 32
	streamNonceSize   = 12
	streamHeaderSize  = 4 + 1 + 4 + streamSaltSize + streamNonceSize // 53 bytes
	maxStreamChunkLen = 16 << 20
)

func chunkNonce(base [streamNonceSize]byte, seq uint64) []byte {
	n := make([]byte, streamNonceSize)
	copy(n, base[:])
	var sb [8]byte
	binary.BigEndian.PutUint64(sb[:], seq)
	for i := range 8 {
		n[streamNonceSize-8+i] ^= sb[i]
	}
	return n
}

func chunkAAD(header []byte, seq uint64, final bool, label string) []byte {
	f := byte(0)
	if final {
		f = 1
	}
	h := sha256.Sum256(append([]byte{}, header...))
	out := make([]byte, 0, len(h)+8+1+len(label))
	out = append(out, h[:]...)
	var sb [8]byte
	binary.BigEndian.PutUint64(sb[:], seq)
	out = append(out, sb[:]...)
	out = append(out, f)
	out = append(out, label...)
	return out
}

// EncryptStream writes a chunked streaming AES-256-GCM archive using the HKDF backup subkey.
// Every chunk binds header hash, sequence counter, final-chunk flag, and AAD label to prevent
// reordering, splicing, modification, or silent truncation in constant low memory.
func (c *Cipher) EncryptStream(r io.Reader, w io.Writer, label string, chunkSize int) error {
	if chunkSize <= 0 {
		chunkSize = DefaultChunkSize
	}
	if chunkSize > maxStreamChunkLen {
		return errors.New("chunk size too large")
	}
	if err := ValidateAAD(label); err != nil {
		return err
	}
	aead, err := c.BackupAEAD()
	if err != nil {
		return err
	}
	var salt [streamSaltSize]byte
	var baseNonce [streamNonceSize]byte
	if _, err := io.ReadFull(rand.Reader, salt[:]); err != nil {
		return err
	}
	if _, err := io.ReadFull(rand.Reader, baseNonce[:]); err != nil {
		return err
	}
	// Derive per-stream key mixing backup subkey + random stream salt via HKDF.
	backupKey, err := c.BackupKey()
	if err != nil {
		return err
	}
	streamKey, err := DeriveSubkey(backupKey, PurposeBackup+":"+string(salt[:]))
	if err != nil {
		return err
	}
	streamAEAD, err := newAEADFromKey(streamKey)
	if err != nil {
		return err
	}
	_ = aead

	header := make([]byte, streamHeaderSize)
	copy(header[0:4], StreamMagic)
	header[4] = StreamVersion
	binary.BigEndian.PutUint32(header[5:9], uint32(chunkSize))
	copy(header[9:9+streamSaltSize], salt[:])
	copy(header[9+streamSaltSize:streamHeaderSize], baseNonce[:])
	if _, err := w.Write(header); err != nil {
		return err
	}

	buf := make([]byte, chunkSize)
	var seq uint64
	var lenBuf [5]byte
	for {
		n, rErr := io.ReadFull(r, buf)
		if rErr == io.EOF || rErr == io.ErrUnexpectedEOF {
			// Final chunk (including empty stream when n == 0 and seq == 0).
			sealed := streamAEAD.Seal(nil, chunkNonce(baseNonce, seq), buf[:n], chunkAAD(header, seq, true, label))
			binary.BigEndian.PutUint32(lenBuf[0:4], uint32(len(sealed)))
			lenBuf[4] = 1
			if _, err := w.Write(lenBuf[:]); err != nil {
				return err
			}
			_, err := w.Write(sealed)
			return err
		}
		if rErr != nil {
			return rErr
		}
		sealed := streamAEAD.Seal(nil, chunkNonce(baseNonce, seq), buf[:n], chunkAAD(header, seq, false, label))
		binary.BigEndian.PutUint32(lenBuf[0:4], uint32(len(sealed)))
		lenBuf[4] = 0
		if _, err := w.Write(lenBuf[:]); err != nil {
			return err
		}
		if _, err := w.Write(sealed); err != nil {
			return err
		}
		seq++
	}
}

// DecryptStream verifies and streams a chunked AES-256-GCM archive created by EncryptStream.
func (c *Cipher) DecryptStream(r io.Reader, w io.Writer, label string) error {
	if err := ValidateAAD(label); err != nil {
		return err
	}
	header := make([]byte, streamHeaderSize)
	if _, err := io.ReadFull(r, header); err != nil {
		return fmt.Errorf("read stream header: %w", err)
	}
	if string(header[0:4]) != StreamMagic || header[4] != StreamVersion {
		return errors.New("invalid encrypted stream header")
	}
	chunkSize := binary.BigEndian.Uint32(header[5:9])
	if chunkSize == 0 || chunkSize > maxStreamChunkLen {
		return errors.New("invalid stream chunk size")
	}
	var salt [streamSaltSize]byte
	var baseNonce [streamNonceSize]byte
	copy(salt[:], header[9:9+streamSaltSize])
	copy(baseNonce[:], header[9+streamSaltSize:streamHeaderSize])

	backupKey, err := c.BackupKey()
	if err != nil {
		return err
	}
	streamKey, err := DeriveSubkey(backupKey, PurposeBackup+":"+string(salt[:]))
	if err != nil {
		return err
	}
	streamAEAD, err := newAEADFromKey(streamKey)
	if err != nil {
		return err
	}

	var seq uint64
	var lenBuf [5]byte
	for {
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			if err == io.EOF {
				return errors.New("encrypted stream truncated before final chunk")
			}
			return fmt.Errorf("read chunk header: %w", err)
		}
		ctLen := binary.BigEndian.Uint32(lenBuf[0:4])
		finalFlag := lenBuf[4]
		if finalFlag != 0 && finalFlag != 1 {
			return errors.New("invalid chunk final flag")
		}
		if ctLen < uint32(streamAEAD.Overhead()) || ctLen > chunkSize+uint32(streamAEAD.Overhead()) {
			return errors.New("invalid chunk ciphertext length")
		}
		ct := make([]byte, ctLen)
		if _, err := io.ReadFull(r, ct); err != nil {
			return fmt.Errorf("truncated chunk %d: %w", seq, err)
		}
		final := finalFlag == 1
		pt, err := streamAEAD.Open(nil, chunkNonce(baseNonce, seq), ct, chunkAAD(header, seq, final, label))
		if err != nil {
			return fmt.Errorf("chunk %d authentication failed: %w", seq, err)
		}
		if len(pt) > 0 {
			if _, err := w.Write(pt); err != nil {
				return err
			}
		}
		if final {
			// Verify zero trailing bytes (prevent appended spliced data).
			var extra [1]byte
			if n, err := r.Read(extra[:]); n > 0 || (err != nil && err != io.EOF) {
				return errors.New("unexpected trailing data after final chunk")
			}
			return nil
		}
		seq++
	}
}
