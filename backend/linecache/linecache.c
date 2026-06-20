#include "linecache.h"
#include <stdlib.h>
#include <string.h>

/* Direct-mapped: slot index = lineId % CACHE_CAPACITY */
static int slot_idx(int lineId) {
    return lineId % CACHE_CAPACITY;
}

static void slot_clear(CacheSlot* s) {
    s->tag     = -1;
    s->version = 0;
    s->content[0] = '\0';
}

LineCache* lc_create(void) {
    LineCache* c = (LineCache*)calloc(1, sizeof(LineCache));
    if (!c) return NULL;
    for (int i = 0; i < CACHE_CAPACITY; i++) {
        slot_clear(&c->slots[i]);
    }
    c->windowStart = 0;
    c->windowEnd   = 0;
    return c;
}

void lc_destroy(LineCache* c) {
    if (c) free(c);
}

/*
 * lc_query_range:
 * For each id in [start, end):
 *   - if slot.tag == id → HIT (recycled, do nothing)
 *   - else              → MISS: evict old occupant, add id to out_missing[]
 *
 * out_missing must point to an array of at least (end-start) ints.
 * *out_miss_count is set to the number of misses.
 */
void lc_query_range(LineCache* c, int start, int end,
                    int* out_missing, int* out_miss_count) {
    int miss_count = 0;
    for (int id = start; id < end; id++) {
        int idx = slot_idx(id);
        CacheSlot* s = &c->slots[idx];
        if (s->tag == id) {
            /* HIT — already cached, nothing to do */
        } else {
            /* MISS — evict old occupant, record as missing */
            slot_clear(s);
            out_missing[miss_count++] = id;
        }
    }
    *out_miss_count = miss_count;
    c->windowStart = start;
    c->windowEnd   = end;
}

void lc_store(LineCache* c, int lineId, int version, const char* content) {
    int idx = slot_idx(lineId);
    CacheSlot* s = &c->slots[idx];
    s->tag     = lineId;
    s->version = version;
    strncpy(s->content, content, MAX_CONTENT_LEN - 1);
    s->content[MAX_CONTENT_LEN - 1] = '\0';
}

const CacheSlot* lc_get(const LineCache* c, int lineId) {
    int idx = slot_idx(lineId);
    const CacheSlot* s = &c->slots[idx];
    if (s->tag == lineId) {
        return s;
    }
    return NULL;
}

void lc_update_content(LineCache* c, int lineId, int version, const char* content) {
    int idx = slot_idx(lineId);
    CacheSlot* s = &c->slots[idx];
    if (s->tag == lineId) {
        s->version = version;
        strncpy(s->content, content, MAX_CONTENT_LEN - 1);
        s->content[MAX_CONTENT_LEN - 1] = '\0';
    }
}

void lc_evict(LineCache* c, int lineId) {
    int idx = slot_idx(lineId);
    CacheSlot* s = &c->slots[idx];
    if (s->tag == lineId) {
        slot_clear(s);
    }
}
