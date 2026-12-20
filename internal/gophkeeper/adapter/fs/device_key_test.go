package fs

import (
	"bytes"
	"os"
	"runtime"
	"testing"
)

func TestLoadOrCreateDeviceKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	priv1, pub1, err := LoadOrCreateDeviceKey()
	if err != nil {
		t.Fatalf("LoadOrCreateDeviceKey: %v", err)
	}
	if len(priv1) != 32 || len(pub1) != 32 {
		t.Fatalf("unexpected key sizes: priv=%d pub=%d", len(priv1), len(pub1))
	}

	priv2, pub2, err := LoadOrCreateDeviceKey()
	if err != nil {
		t.Fatalf("second LoadOrCreateDeviceKey: %v", err)
	}
	if !bytes.Equal(priv1, priv2) || !bytes.Equal(pub1, pub2) {
		t.Fatal("second call generated a new key")
	}

	priv3, pub3, err := LoadDevicePrivateKey()
	if err != nil {
		t.Fatalf("LoadDevicePrivateKey: %v", err)
	}
	if !bytes.Equal(priv1, priv3) || !bytes.Equal(pub1, pub3) {
		t.Fatal("LoadDevicePrivateKey returned another key")
	}

	path, err := devicePrivateKeyPath()
	if err != nil {
		t.Fatalf("devicePrivateKeyPath: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat key file: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("key file mode = %o, want 600", info.Mode().Perm())
	}
}

func TestLoadDevicePrivateKeyMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	_, _, err := LoadDevicePrivateKey()
	if err == nil {
		t.Fatal("expected error for missing key")
	}
	const want = "сначала создайте файл-запрос на этом устройстве"
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}
}

func TestDeviceKeyLoader(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	priv, pub, err := LoadOrCreateDeviceKey()
	if err != nil {
		t.Fatalf("LoadOrCreateDeviceKey: %v", err)
	}
	gotPriv, gotPub, err := DeviceKeyLoader{}.LoadDevicePrivateKey()
	if err != nil {
		t.Fatalf("LoadDevicePrivateKey: %v", err)
	}
	if !bytes.Equal(priv, gotPriv) || !bytes.Equal(pub, gotPub) {
		t.Fatal("DeviceKeyLoader returned another key")
	}
}
