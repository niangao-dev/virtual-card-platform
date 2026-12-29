package wallet

import (
	"encoding/hex"
	"strings"

	"github.com/btcsuite/btcd/btcutil/base58"
)

// TronUSDT 是 TRON 主网的 USDT 合约。
const TronUSDT = "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t"

// ValidTron 校验地址格式和校验码，并排除误填的 USDT 合约地址。
func ValidTron(addr string) bool {
	b, version, err := base58.CheckDecode(addr)
	return err == nil && version == 0x41 && len(b) == 20 && addr != TronUSDT
}

// SolanaUSDT 是 Solana 主网 USDT 的 mint。
const SolanaUSDT = "Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB"

// ValidSolana 校验钱包地址；Solana 地址没有校验码，只能查长度。
func ValidSolana(addr string) bool {
	return len(base58.Decode(addr)) == 32 && addr != SolanaUSDT
}

// ValidEVM 要求地址带大小写校验（EIP-55），抄错一位就能发现。
func ValidEVM(addr string) bool {
	b, err := hex.DecodeString(strings.TrimPrefix(addr, "0x"))
	return err == nil && len(b) == 20 && checksum(b) == addr
}
