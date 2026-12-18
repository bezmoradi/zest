package keychain

import (
	"errors"
	"os"
	"path/filepath"
)

const keychainNeeds = "Zest needs a Secret Service, such as GNOME Keyring or KWallet, running and unlocked on the D-Bus session bus"

func sessionReady() error {
	if address := os.Getenv("DBUS_SESSION_BUS_ADDRESS"); address != "" && address != "autolaunch:" {
		return nil
	}
	if runtime := os.Getenv("XDG_RUNTIME_DIR"); runtime != "" {
		if info, err := os.Stat(filepath.Join(runtime, "bus")); err == nil && info.Mode().Type() == os.ModeSocket {
			return nil
		}
	}
	return errors.New("there is no D-Bus session bus: DBUS_SESSION_BUS_ADDRESS is not set and $XDG_RUNTIME_DIR/bus is not a socket")
}
