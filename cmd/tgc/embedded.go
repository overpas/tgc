package main

import "encoding/hex"

func unscramble(key, scrambled string) (string, bool) {
	keyBytes, keyErr := hex.DecodeString(key)
	data, dataErr := hex.DecodeString(scrambled)

	if keyErr != nil || dataErr != nil || len(keyBytes) == 0 || len(data) == 0 {
		return "", false
	}

	plain := make([]byte, len(data))
	for index, value := range data {
		plain[index] = value ^ keyBytes[index%len(keyBytes)]
	}

	return string(plain), true
}

func embeddedCredentials() (string, string) {
	appID, idOK := unscramble(scrambleKey, appIDScrambled)
	hash, hashOK := unscramble(scrambleKey, appHashScrambled)

	if !idOK || !hashOK {
		return "", ""
	}

	return appID, hash
}
