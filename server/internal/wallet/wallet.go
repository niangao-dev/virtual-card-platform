// Package wallet 从扩展公钥（xpub）派生用户的充值地址。
// 服务器只有公钥，能收款和查账，动不了钱；助记词由站长离线保管。
package wallet

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/tyler-smith/go-bip39"
	"golang.org/x/crypto/sha3"
)

type Deriver struct{ external *hdkeychain.ExtendedKey }

// New 接受 m/44'/60'/0' 的 xpub，派生路径与 MetaMask 一致。
func New(xpub string) (*Deriver, error) {
	k, err := hdkeychain.NewKeyFromString(xpub)
	if err != nil {
		return nil, fmt.Errorf("DEPOSIT_XPUB 无效: %w", err)
	}
	if k.IsPrivate() {
		return nil, errors.New("DEPOSIT_XPUB 是私钥（xprv），请换成 xpub，不要把私钥放到服务器")
	}
	ext, err := k.Derive(0)
	if err != nil {
		return nil, err
	}
	return &Deriver{ext}, nil
}

func (d *Deriver) Address(index uint32) (string, error) {
	k, err := d.external.Derive(index)
	if err != nil {
		return "", err
	}
	pub, err := k.ECPubKey()
	if err != nil {
		return "", err
	}
	return checksum(keccak(pub.SerializeUncompressed()[1:])[12:]), nil
}

// Generate 生成新的助记词和对应的 xpub。
func Generate() (mnemonic, xpub string, err error) {
	entropy, err := bip39.NewEntropy(256)
	if err != nil {
		return "", "", err
	}
	if mnemonic, err = bip39.NewMnemonic(entropy); err != nil {
		return "", "", err
	}
	xpub, err = XPub(mnemonic)
	return mnemonic, xpub, err
}

func XPub(mnemonic string) (string, error) {
	seed, err := bip39.NewSeedWithErrorChecking(mnemonic, "")
	if err != nil {
		return "", err
	}
	k, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	if err != nil {
		return "", err
	}
	for _, i := range []uint32{44, 60, 0} {
		if k, err = k.Derive(hdkeychain.HardenedKeyStart + i); err != nil {
			return "", err
		}
	}
	pub, err := k.Neuter()
	if err != nil {
		return "", err
	}
	return pub.String(), nil
}

func keccak(b []byte) []byte {
	h := sha3.NewLegacyKeccak256()
	h.Write(b)
	return h.Sum(nil)
}

// checksum 按 EIP-55 用大小写编码校验位。
func checksum(addr []byte) string {
	s := hex.EncodeToString(addr)
	h := hex.EncodeToString(keccak([]byte(s)))
	var b strings.Builder
	b.WriteString("0x")
	for i, c := range s {
		if c >= 'a' && h[i] >= '8' {
			c -= 'a' - 'A'
		}
		b.WriteRune(c)
	}
	return b.String()
}
