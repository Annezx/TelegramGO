package storage

import (
	"container/list"
	"fmt"
	"os"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/mediax"
)

// BitmapCache is a bounded thread-safe LRU cache of decoded & scaled *ui.Bitmap instances
// preventing unbounded GPU texture / RAM growth across media-heavy chats and account switches.
type BitmapCache struct {
	mu       sync.Mutex
	capacity int
	items    map[string]*list.Element
	order    *list.List
}

type bitmapEntry struct {
	key string
	bmp *ui.Bitmap
}

// NewBitmapCache creates an LRU bitmap cache holding at most capacity decoded bitmaps.
func NewBitmapCache(capacity int) *BitmapCache {
	if capacity <= 0 {
		capacity = 64
	}
	return &BitmapCache{
		capacity: capacity,
		items:    make(map[string]*list.Element, capacity),
		order:    list.New(),
	}
}

// Peek returns a cached *ui.Bitmap without touching disk or decoding on cache miss.
func (c *BitmapCache) Peek(path string, maxSide int) (*ui.Bitmap, bool) {
	if path == "" {
		return nil, false
	}
	key := fmt.Sprintf("%s#%d", path, maxSide)
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.order.MoveToFront(el)
		return el.Value.(*bitmapEntry).bmp, true
	}
	return nil, false
}

// Load decodes (and downscales to maxSide) an image file from disk, caching the resulting *ui.Bitmap.
// Supports PNG, JPEG, GIF, BMP, WebP (static lossy/lossless/alpha & animated first frame),
// and WebM (first video frame with alpha channel when present).
func (c *BitmapCache) Load(path string, maxSide int) (*ui.Bitmap, error) {
	if path == "" {
		return nil, os.ErrNotExist
	}
	key := fmt.Sprintf("%s#%d", path, maxSide)

	c.mu.Lock()
	if el, ok := c.items[key]; ok {
		c.order.MoveToFront(el)
		bmp := el.Value.(*bitmapEntry).bmp
		c.mu.Unlock()
		return bmp, nil
	}
	c.mu.Unlock()

	var (
		bmp *ui.Bitmap
		err error
	)

	// Fast path for WebM files (video stickers / webm images): decode first frame directly
	// without reading huge multi-megabyte video files wholly into RAM.
	if mediax.IsWebMFile(path) {
		img, _, _, _, werr := mediax.DecodeWebMFirstFrame(path, maxSide)
		if werr != nil || img == nil {
			if werr == nil {
				werr = os.ErrInvalid
			}
			return nil, werr
		}
		bmp = ui.NewBitmap(img)
	} else {
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil, rerr
		}
		if maxSide > 0 {
			bmp, err = ui.DecodeBitmapScaled(raw, maxSide)
		} else {
			bmp, err = ui.DecodeBitmap(raw)
		}
		if err != nil {
			// Fallback to extended pure-Go decoder (animated WebP, WebM with non-standard ext, etc.).
			if img, derr := mediax.DecodeStillImage(raw); derr == nil && img != nil {
				if maxSide > 0 {
					img = mediax.DownscaleImage(img, maxSide)
				}
				bmp = ui.NewBitmap(img)
				err = nil
			}
		}
		if err != nil {
			return nil, err
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.order.MoveToFront(el)
		return el.Value.(*bitmapEntry).bmp, nil
	}
	el := c.order.PushFront(&bitmapEntry{key: key, bmp: bmp})
	c.items[key] = el
	for c.order.Len() > c.capacity {
		back := c.order.Back()
		if back == nil {
			break
		}
		ev := back.Value.(*bitmapEntry)
		ev.bmp.ReleasePixels()
		delete(c.items, ev.key)
		c.order.Remove(back)
	}
	return bmp, nil
}

// Clear evicts all cached bitmaps (useful when switching away from an inactive account).
func (c *BitmapCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for el := c.order.Front(); el != nil; el = el.Next() {
		ev := el.Value.(*bitmapEntry)
		ev.bmp.ReleasePixels()
	}
	c.items = make(map[string]*list.Element, c.capacity)
	c.order.Init()
}
