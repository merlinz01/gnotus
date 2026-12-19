package password

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// Made with argon2-cffi's PasswordHasher
const (
	pyHash      = "$argon2id$v=19$m=65536,t=3,p=4$SjueRB6+GGBMXQqH31exew$VKUCjYmwjh1yw4G1rQi1mOTsIFNJM0IJH2+ZAjpTsDM"
	pyHashCost2 = "$argon2id$v=19$m=65536,t=2,p=4$vCU6JQDQsv0N0kq57ZGLuQ$TlYBRJ5Bvbj4PpRh8QWjl/IXHDA13P2wRULnw+iqKvA"
)

func TestCheckPythonHash(t *testing.T) {
	if ok, rehash := Check(pyHash, "s3cret pw"); !ok || rehash {
		t.Fatalf("Check = %v, %v", ok, rehash)
	}
	if ok, _ := Check(pyHash, "wrong"); ok {
		t.Fatal("wrong password accepted")
	}
	if ok, rehash := Check(pyHashCost2, "s3cret pw"); !ok || !rehash {
		t.Fatalf("Check with other parameters = %v, %v", ok, rehash)
	}
}

func TestHash(t *testing.T) {
	hash := Hash("password")
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Fatalf("unexpected hash %q", hash)
	}
	if ok, rehash := Check(hash, "password"); !ok || rehash {
		t.Fatalf("Check = %v, %v", ok, rehash)
	}
	for _, invalid := range []string{"", "password", "$argon2id$v=19$m=65536,t=3,p=4$abc"} {
		if ok, _ := Check(invalid, "password"); ok {
			t.Fatalf("invalid hash %q accepted", invalid)
		}
	}
}

func TestConcurrencyLimit(t *testing.T) {
	original := derive
	t.Cleanup(func() { derive = original })
	var mu sync.Mutex
	running, most := 0, 0
	derive = func(_ bool, _, _ []byte, _, _ uint32, _ uint8, keyLen uint32) []byte {
		mu.Lock()
		running++
		most = max(most, running)
		mu.Unlock()
		time.Sleep(10 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		return make([]byte, keyLen)
	}
	var wg sync.WaitGroup
	for range 3 * maxConcurrent {
		wg.Go(func() { Hash("password") })
	}
	wg.Wait()
	if most != maxConcurrent {
		t.Fatalf("%d hashes ran at once, want %d", most, maxConcurrent)
	}
}
