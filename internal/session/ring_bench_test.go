package session

import "testing"

// The ring's two steady states. Write is measured with the ring already full,
// which is where every long-lived session spends its time: what a write costs
// then is what a shell's output costs on the way to a client.
func BenchmarkRingWriteFull(b *testing.B) {
	r := NewRing(ringCapacity)
	chunk := make([]byte, 32<<10)
	for i := range chunk {
		chunk[i] = byte('a' + i%26)
	}
	for range 2 * ringCapacity / len(chunk) {
		r.Write(chunk)
	}
	b.SetBytes(int64(len(chunk)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		r.Write(chunk)
	}
}

func BenchmarkRingReadFrom(b *testing.B) {
	r := NewRing(ringCapacity)
	chunk := make([]byte, 32<<10)
	r.Write(chunk)
	start := r.Start()
	b.SetBytes(int64(len(chunk)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, _, _ = r.ReadFrom(start); false {
			b.Fatal("unreachable")
		}
	}
}
