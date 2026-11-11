// Command bench measures /s/<token> latency over real HTTP.
//
//	go run ./scripts/bench -url http://127.0.0.1:8080/s/TOKEN -n 2000 -c 8
//
// Each request carries a distinct X-Real-IP (honoured because the client is
// on loopback, exactly like Caddy) so the per-IP rate limit is not hit.
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

func main() {
	url := flag.String("url", "", "subscription URL")
	n := flag.Int("n", 2000, "requests")
	c := flag.Int("c", 8, "concurrency")
	ua := flag.String("ua", "clash-verge/v2", "User-Agent")
	flag.Parse()
	if *url == "" {
		fmt.Fprintln(os.Stderr, "-url required")
		os.Exit(2)
	}
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: *c}}
	lat := make([]time.Duration, *n)
	var wg sync.WaitGroup
	var mu sync.Mutex
	errs, size := 0, 0
	jobs := make(chan int)
	start := time.Now()
	for w := 0; w < *c; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				req, _ := http.NewRequest(http.MethodGet, *url, nil)
				req.Header.Set("User-Agent", *ua)
				req.Header.Set("X-Real-IP", fmt.Sprintf("198.18.%d.%d", (i/250)%250, i%250+1))
				t0 := time.Now()
				resp, err := client.Do(req)
				if err != nil {
					mu.Lock()
					errs++
					mu.Unlock()
					continue
				}
				b, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				lat[i] = time.Since(t0)
				mu.Lock()
				if resp.StatusCode != 200 {
					errs++
				}
				size = len(b)
				mu.Unlock()
			}
		}()
	}
	for i := 0; i < *n; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	total := time.Since(start)
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	p := func(q float64) time.Duration { return lat[int(float64(len(lat)-1)*q)] }
	fmt.Printf("requests=%d concurrency=%d errors=%d body=%dB total=%s rps=%.0f\n", *n, *c, errs, size, total.Round(time.Millisecond), float64(*n)/total.Seconds())
	fmt.Printf("p50=%s p95=%s p99=%s max=%s\n", p(0.50), p(0.95), p(0.99), lat[len(lat)-1])
}
