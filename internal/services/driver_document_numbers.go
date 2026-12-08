package services

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

const driverDocumentCiphertextVersion byte = 1

var errDriverDocumentCiphertext = errors.New("invalid driver document ciphertext")

type DriverDocumentNumbers struct {
	aead cipher.AEAD
}

func NewDriverDocumentNumbers(encodedKey string) (*DriverDocumentNumbers, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encodedKey))
	if err != nil || len(key) != 32 {
		return nil, errors.New("DRIVER_DOCUMENT_ENCRYPTION_KEY must encode 32 bytes in standard base64")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &DriverDocumentNumbers{aead: aead}, nil
}

func (n *DriverDocumentNumbers) seal(number, objectKey string) []byte {
	return n.aead.Seal([]byte{driverDocumentCiphertextVersion}, nil, []byte(number), []byte(objectKey))
}

func (n *DriverDocumentNumbers) open(ciphertext []byte, objectKey string) (string, error) {
	if len(ciphertext) <= n.aead.Overhead() || ciphertext[0] != driverDocumentCiphertextVersion {
		return "", errDriverDocumentCiphertext
	}
	plain, err := n.aead.Open(nil, nil, ciphertext[1:], []byte(objectKey))
	if err != nil {
		return "", errDriverDocumentCiphertext
	}
	return string(plain), nil
}

type driverDocument struct {
	ID               uint
	DriverUserID     int
	VehicleID        *uint
	Kind             string
	ObjectKey        string
	NumberCiphertext []byte
	CreatedAt        time.Time
}

func (n *DriverDocumentNumbers) store(tx *gorm.DB, document driverDocument, number string) error {
	document.NumberCiphertext = n.seal(number, document.ObjectKey)
	return tx.Create(&document).Error
}

type driverSubmissionAudit struct {
	ID            string
	DriverUserID  int
	DocumentCount int
	CreatedAt     time.Time
}
