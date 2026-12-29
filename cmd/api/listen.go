package main

import "errors"

// The appliance may listen on its container interface, while release Compose
// must publish that port on host loopback only. Host development stays local.
func listenAddress(value, mode string) (string, error) {
	switch value {
	case "", "127.0.0.1:8080":
		return "127.0.0.1:8080", nil
	case "0.0.0.0:8080":
		if mode != "team" {
			return "", errors.New("container API listener requires API_AUTH_MODE=team")
		}
		return value, nil
	default:
		return "", errors.New("API_LISTEN_ADDRESS must be 127.0.0.1:8080 or 0.0.0.0:8080")
	}
}
