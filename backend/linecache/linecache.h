#ifndef LINECACHE_H
#define LINECACHE_H

#define CACHE_CAPACITY  32
#define MAX_CONTENT_LEN 4096

typedef struct {
    int  tag;
    int  version;
    char content[MAX_CONTENT_LEN];
} CacheSlot;

typedef struct {
    CacheSlot slots[CACHE_CAPACITY];
    int       windowStart;
    int       windowEnd;
} LineCache;

LineCache*       lc_create(void);
void             lc_destroy(LineCache* c);
void             lc_query_range(LineCache* c, int start, int end, int* out_missing, int* out_miss_count);
void             lc_store(LineCache* c, int lineId, int version, const char* content);
const CacheSlot* lc_get(const LineCache* c, int lineId);
void             lc_update_content(LineCache* c, int lineId, int version, const char* content);
void             lc_evict(LineCache* c, int lineId);

#endif
