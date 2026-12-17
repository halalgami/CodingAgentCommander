package capability

import (
	"container/list"
	"sync"
	"time"
)

// cacheSize bounds the extraction cache. Claude Code resends the whole history
// each turn, so the same image or PDF comes back until it scrolls out of
// context; caching makes the second sighting free (no OCR, no helper call).
const cacheSize = 256

type lru struct {
	mu    sync.Mutex
	order *list.List
	items map[string]*list.Element
}

type entry struct {
	key   string
	value cached
}

type cached struct {
	text    string
	notice  *Notice
	expires time.Time // zero: kept until evicted; set for helper failures
	media   string    // flattened images: the replacement's media type
	// noCache: a temporary condition (a local Ollama that isn't running)
	// that the user can fix at once; remembering it would outlast the fix.
	noCache bool
}

func newLRU() *lru { return &lru{order: list.New(), items: map[string]*list.Element{}} }

func (c *lru) get(k string, now time.Time) (cached, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[k]; ok {
		v := el.Value.(*entry).value
		if !v.expires.IsZero() && now.After(v.expires) {
			c.order.Remove(el)
			delete(c.items, k)
			return cached{}, false
		}
		c.order.MoveToFront(el)
		return v, true
	}
	return cached{}, false
}

func (c *lru) put(k string, v cached) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[k]; ok {
		el.Value.(*entry).value = v
		c.order.MoveToFront(el)
		return
	}
	c.items[k] = c.order.PushFront(&entry{key: k, value: v})
	for c.order.Len() > cacheSize {
		old := c.order.Back()
		c.order.Remove(old)
		delete(c.items, old.Value.(*entry).key)
	}
}
