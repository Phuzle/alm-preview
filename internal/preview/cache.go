package preview

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/gitx"
	"github.com/phuzle/alm-preview/internal/state"
)

// Cache keeps what the API's reads ask Docker, alm and git, so a busy Mac
// doesn't make every page wait on them (T-01). The API service has one;
// the CLI has none and asks every time.
//
//   - Docker: one `docker ps -a` for every preview, ports included.
//   - alm: `alm proxy ls --json` and each group asked for, once per refresh.
//   - git: branch and commit per folder, until its HEAD moves.
//   - memory: `docker stats` in the background, at most every MemoryEvery;
//     a read never waits for it.
//   - volumes: every volume with its size (`docker system df -v`, which
//     can take half a minute) in the background, at most every
//     VolumesEvery or after an action; a read never waits for it.
//   - the Doctor page's report, computed in the background at most every
//     DoctorEvery or after an action; only the first read (or one asking
//     for a fresh one) waits.
//
// A read gets what the cache has when it is younger than TTL. When it is
// older, the read still gets it at once and a refresh starts in the
// background. A read waits only when nothing is cached or what is cached
// is older than MaxAge (after an idle spell with no dashboard polling). Loads are
// single-flight: readers that arrive while one runs share it. Invalidate
// (after an action) drops everything, so the next read waits for the truth.
type Cache struct {
	TTL          time.Duration // 0 means 2 s
	MaxAge       time.Duration // older than this, a read waits for a load; 0 means 30 s
	MemoryEvery  time.Duration // 0 means 30 s
	VolumesEvery time.Duration // 0 means 5 min
	DoctorEvery  time.Duration // 0 means 1 min
	// LoadTimeout bounds one load. Loads don't follow the request that
	// started them: others may be waiting. 0 means 30 s.
	LoadTimeout time.Duration

	// Where the data comes from; tests replace them.
	ps     func(ctx context.Context) (map[string][]dock.Container, error)
	routes func(ctx context.Context) (map[string]alm.Route, error)
	group  func(ctx context.Context, name string) ([]alm.Route, error)
	stats  func(ctx context.Context, names []string) map[string]string
	vols   func(ctx context.Context) ([]dock.VolumeInfo, error)

	git gitx.Cache

	mu      sync.Mutex
	entries map[string]*entry
	gen     int // bumped by Invalidate: loads started before it are discarded

	mem     map[string]string
	memAt   time.Time
	memBusy bool

	volList  []dock.VolumeInfo
	volAt    time.Time // when volList was read; zero before
	volBusy  bool
	volStale bool // an action ran since volList was read

	docRep   *DoctorReport
	docErr   error
	docAt    time.Time
	docStale bool
	docBusy  chan struct{} // closed when the running report ends
}

// NewCache makes a cache that reads the real Docker, alm and git.
func NewCache() *Cache {
	return &Cache{ps: dock.All, routes: alm.Routes, group: alm.Group, stats: dock.Memory, vols: dock.VolumeList}
}

type entry struct {
	val  any
	err  error
	at   time.Time     // when val was read; zero while the first load runs
	busy chan struct{} // closed when the running load ends; nil when none runs
}

func (c *Cache) ttl() time.Duration {
	if c.TTL > 0 {
		return c.TTL
	}
	return 2 * time.Second
}

func (c *Cache) maxAge() time.Duration {
	if c.MaxAge > 0 {
		return c.MaxAge
	}
	return 30 * time.Second
}

func (c *Cache) loadTimeout() time.Duration {
	if c.LoadTimeout > 0 {
		return c.LoadTimeout
	}
	return 30 * time.Second
}

// get returns key's value. fresh: wait for a load newer than this read
// (the hub's poll) rather than take what is cached. What is older than
// MaxAge is never served: the read waits as if nothing were cached.
func (c *Cache) get(ctx context.Context, key string, fresh bool, load func(context.Context) (any, error)) (any, error) {
	for {
		c.mu.Lock()
		if c.entries == nil {
			c.entries = map[string]*entry{}
		}
		e := c.entries[key]
		if e == nil {
			e = &entry{}
			c.entries[key] = e
		}
		has := !e.at.IsZero() && e.err == nil
		if has && !fresh && time.Since(e.at) < c.maxAge() {
			if time.Since(e.at) >= c.ttl() {
				c.startLocked(e, load) // old: answer now, refresh behind
			}
			v := e.val
			c.mu.Unlock()
			return v, nil
		}
		busy := c.startLocked(e, load)
		c.mu.Unlock()
		select {
		case <-busy:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		c.mu.Lock()
		cur := c.entries[key]
		if cur == e && !e.at.IsZero() {
			v, err := e.val, e.err
			c.mu.Unlock()
			return v, err
		}
		c.mu.Unlock()
		// Invalidated while it loaded: load again.
		fresh = true
	}
}

// prefetch starts a load of key, without waiting, unless what is cached is
// younger than TTL or a load runs.
func (c *Cache) prefetch(key string, load func(context.Context) (any, error)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]*entry{}
	}
	e := c.entries[key]
	if e == nil {
		e = &entry{}
		c.entries[key] = e
	}
	if !e.at.IsZero() && e.err == nil && time.Since(e.at) < c.ttl() {
		return
	}
	c.startLocked(e, load)
}

// Warm starts reading Docker, alm's links and the named alm groups at the
// same time, without waiting: the reads that follow then wait for the
// slowest of them, not for all of them one after another. The API service
// warms at start, so its first page doesn't wait either.
func (c *Cache) Warm(groups ...string) {
	c.prefetch("docker", func(ctx context.Context) (any, error) { return c.ps(ctx) })
	c.prefetch("routes", func(ctx context.Context) (any, error) { return c.routes(ctx) })
	for _, g := range groups {
		if g == "" {
			continue
		}
		c.prefetch("group:"+g, func(ctx context.Context) (any, error) { return c.group(ctx, g) })
	}
}

// startLocked starts a load of key unless one runs, and returns the channel
// closed when it ends.
func (c *Cache) startLocked(e *entry, load func(context.Context) (any, error)) chan struct{} {
	if e.busy != nil {
		return e.busy
	}
	busy := make(chan struct{})
	e.busy = busy
	gen := c.gen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), c.loadTimeout())
		v, err := load(ctx)
		cancel()
		c.mu.Lock()
		if c.gen == gen {
			e.val, e.err, e.at = v, err, time.Now()
		}
		e.busy = nil
		close(busy)
		c.mu.Unlock()
	}()
	return busy
}

// Invalidate drops everything cached: something just changed.
func (c *Cache) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	c.volStale, c.docStale = true, true
	for k, e := range c.entries {
		if e.busy != nil {
			// Its load still ends and wakes its readers; the result is
			// thrown away (gen moved), and the next read loads again.
			c.entries[k] = &entry{}
			continue
		}
		delete(c.entries, k)
	}
}

// Refresh reads Docker and alm again now and waits for it (the events hub,
// before each poll). Readers waiting meanwhile share the same load.
func (c *Cache) Refresh(ctx context.Context) error {
	var groups []string
	c.mu.Lock()
	for k := range c.entries {
		if name, ok := cutPrefix(k, "group:"); ok {
			groups = append(groups, name)
		}
	}
	c.mu.Unlock()
	var wg sync.WaitGroup
	for _, g := range groups {
		wg.Go(func() { _, _ = c.almGroup(ctx, g, true) })
	}
	wg.Go(func() { _, _ = c.almRoutes(ctx, true) })
	_, err := c.containers(ctx, true)
	wg.Wait()
	return err
}

// Age is how old the Docker data is; 0 before the first read.
func (c *Cache) Age() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.entries["docker"]; e != nil && !e.at.IsZero() {
		return time.Since(e.at)
	}
	return 0
}

func (c *Cache) containers(ctx context.Context, fresh bool) (map[string][]dock.Container, error) {
	v, err := c.get(ctx, "docker", fresh, func(ctx context.Context) (any, error) { return c.ps(ctx) })
	if err != nil {
		return nil, err
	}
	return v.(map[string][]dock.Container), nil
}

func (c *Cache) almRoutes(ctx context.Context, fresh bool) (map[string]alm.Route, error) {
	v, err := c.get(ctx, "routes", fresh, func(ctx context.Context) (any, error) { return c.routes(ctx) })
	if err != nil {
		return nil, err
	}
	return v.(map[string]alm.Route), nil
}

func (c *Cache) almGroup(ctx context.Context, name string, fresh bool) ([]alm.Route, error) {
	v, err := c.get(ctx, "group:"+name, fresh, func(ctx context.Context) (any, error) { return c.group(ctx, name) })
	if err != nil {
		return nil, err
	}
	return v.([]alm.Route), nil
}

// memory returns the last memory figures read, and starts a new read in
// the background when they are older than MemoryEvery. It never waits.
func (c *Cache) memory(names []string) map[string]string {
	every := c.MemoryEvery
	if every <= 0 {
		every = 30 * time.Second
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.memBusy && time.Since(c.memAt) >= every && len(names) > 0 {
		c.memBusy = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), c.loadTimeout())
			m := c.stats(ctx, names)
			cancel()
			c.mu.Lock()
			c.mem, c.memAt, c.memBusy = m, time.Now(), false
			c.mu.Unlock()
		}()
	}
	return c.mem
}

// volumes returns the last volume list read and when it was read (zero
// before the first), and starts a new read in the background when it is
// older than VolumesEvery or an action ran since. It never waits.
func (c *Cache) volumes() ([]dock.VolumeInfo, time.Time) {
	every := c.VolumesEvery
	if every <= 0 {
		every = 5 * time.Minute
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.volBusy && c.vols != nil && (c.volStale || time.Since(c.volAt) >= every) {
		c.volBusy, c.volStale = true, false
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			l, err := c.vols(ctx)
			cancel()
			c.mu.Lock()
			if err == nil {
				c.volList, c.volAt = l, time.Now()
			}
			c.volBusy = false
			c.mu.Unlock()
		}()
	}
	return c.volList, c.volAt
}

// ForgetVolume drops a volume just deleted from the last list read, and
// marks the list stale so the next read checks with Docker.
func (c *Cache) ForgetVolume(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.volList = slices.DeleteFunc(slices.Clone(c.volList), func(v dock.VolumeInfo) bool { return v.Name == name })
	c.volStale = true
}

// doctor returns the last report, and starts a new one in the background
// when it is older than DoctorEvery or an action ran since. It waits only
// when there is none yet, or for a fresh one.
func (c *Cache) doctor(ctx context.Context, fresh bool, load func(context.Context) (*DoctorReport, error)) (*DoctorReport, error) {
	every := c.DoctorEvery
	if every <= 0 {
		every = time.Minute
	}
	c.mu.Lock()
	rep := c.docRep
	busy := c.docBusy
	if busy == nil && (rep == nil || fresh || c.docStale || time.Since(c.docAt) >= every) {
		busy = make(chan struct{})
		c.docBusy, c.docStale = busy, false
		go func() {
			lctx, cancel := context.WithTimeout(context.Background(), c.loadTimeout())
			r, err := load(lctx)
			cancel()
			c.mu.Lock()
			if err == nil {
				c.docRep, c.docAt = r, time.Now()
			}
			c.docErr = err
			c.docBusy = nil
			close(busy)
			c.mu.Unlock()
		}()
	}
	c.mu.Unlock()
	if rep != nil && !fresh || busy == nil {
		return rep, nil
	}
	select {
	case <-busy:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.docRep == nil {
		return nil, c.docErr
	}
	return c.docRep, nil
}

func cutPrefix(s, p string) (string, bool) {
	if len(s) >= len(p) && s[:len(p)] == p {
		return s[len(p):], true
	}
	return "", false
}

// The Env's reads go through its Cache when it has one.

// warm starts every load the reads of these previews will need (Warm).
func (e *Env) warm(st *state.State, ps ...*state.Preview) {
	if e.Cache == nil {
		return
	}
	var groups []string
	for _, p := range ps {
		groups = append(groups, p.Group)
		if pr := st.Projects[p.Project]; pr != nil {
			groups = append(groups, pr.Group)
		}
	}
	e.Cache.Warm(groups...)
}

// WarmAll is Warm for every preview in state.
func (c *Cache) WarmAll(home string) {
	e := &Env{Home: home, Cache: c}
	st, err := e.store().Load()
	if err != nil {
		return
	}
	e.warm(st, st.Sorted("")...)
	c.volumes() // the Data page's sizes take longest: start them now
}

func (e *Env) containersOf(ctx context.Context, project string) ([]dock.Container, error) {
	if e.Cache == nil {
		return dock.Containers(ctx, project)
	}
	all, err := e.Cache.containers(ctx, false)
	if err != nil {
		return nil, err
	}
	return all[project], nil
}

// hostPort is dock.HostPort, from docker ps's ports when c came from it.
func (e *Env) hostPort(ctx context.Context, c dock.Container, cport int) string {
	if c.Ports != nil {
		return c.Ports[cport]
	}
	return dock.HostPort(ctx, c.Name, cport)
}

func (e *Env) almRoutes(ctx context.Context) (map[string]alm.Route, error) {
	if e.Cache == nil {
		return alm.Routes(ctx)
	}
	return e.Cache.almRoutes(ctx, false)
}

func (e *Env) almGroup(ctx context.Context, name string) ([]alm.Route, error) {
	if e.Cache == nil {
		return alm.Group(ctx, name)
	}
	return e.Cache.almGroup(ctx, name, false)
}

func (e *Env) gitInfo(dir string) (branch, commit string) {
	if e.Cache == nil {
		return gitx.Branch(dir), gitx.Commit(dir)
	}
	return e.Cache.git.Info(dir)
}

// volumeList is every volume with its size, and when that was read. With
// a cache it doesn't wait: before the first read it is empty.
func (e *Env) volumeList(ctx context.Context) ([]dock.VolumeInfo, time.Time) {
	if e.Cache == nil {
		l, err := dock.VolumeList(ctx)
		if err != nil {
			return nil, time.Time{}
		}
		return l, time.Now()
	}
	return e.Cache.volumes()
}

func (e *Env) memoryOf(ctx context.Context, names []string) map[string]string {
	if e.Cache == nil {
		return dock.Memory(ctx, names)
	}
	return e.Cache.memory(names)
}
