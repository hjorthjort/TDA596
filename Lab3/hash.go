package main

import (
	"crypto/sha1"
	"fmt"
	"math/big"
	"strings"
)

const m = 160                                           // Keysize in bits, from the paper's notation
var two = big.NewInt(2)                                 // Constant 2, used for computing powers of 2
var hashMod = new(big.Int).Exp(two, big.NewInt(m), nil) // 2^m, used for computing modulo 2^m

func hashString(input string) *big.Int {
	hasher := sha1.New()
	hasher.Write([]byte(input))
	return new(big.Int).SetBytes(hasher.Sum(nil))
}

// jump computes (id + 2^(fingerEntry-1)) mod 2^m, where m is the keysize in bits.
func jump(id *big.Int, fingerEntry int) *big.Int {
	fingerEntryMinus1 := big.NewInt(int64(fingerEntry) - 1)
	jump := new(big.Int).Exp(two, fingerEntryMinus1, nil)
	sum := new(big.Int).Add(id, jump)

	return new(big.Int).Mod(sum, hashMod)
}

// between tests the open interval (start,end), including wraparound.
func between(value, start, end *big.Int, inclusive bool) bool {
	if end.Cmp(start) > 0 {
		// Normal case: start < end
		return (start.Cmp(value) < 0 && value.Cmp(end) < 0) || (inclusive && value.Cmp(end) == 0)
	} else {
		// Wraparound case: start >= end
		return start.Cmp(value) < 0 || value.Cmp(end) < 0 || (inclusive && value.Cmp(end) == 0)
	}
}

func parseID(s string) (*big.Int, error) {
	var id *big.Int
	var ok bool
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		id, ok = new(big.Int).SetString(s[2:], 16)
	} else if len(s) == 40 {
		id, ok = new(big.Int).SetString(s, 16)
	} else {
		id, ok = new(big.Int).SetString(s, 10)
	}
	if !ok || id.Sign() < 0 || id.Cmp(hashMod) >= 0 {
		return nil, fmt.Errorf("ID must be an integer in [0, 2^160)")
	}
	return id, nil
}
