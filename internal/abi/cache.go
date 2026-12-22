package abi

import "sync"

// ClassificationCache reuses classification records between models of any
// plan. Its key holds every input of the classifier, so an entry of another
// plan, schema, family, position, type or representation cannot be found. It
// is an optimization only: a missing entry is classified again.
// Rules: package25 §32; rules/platform/abi.md — §§35,38.
type ClassificationCache struct {
	mutex   sync.Mutex
	entries map[string]cachedClassification
}

type cachedClassification struct {
	primary     ABIArgSpec
	alternative *ABIArgSpec
}

// NewClassificationCache returns an empty cache safe for concurrent use.
// Rules: package25 §32.
func NewClassificationCache() *ClassificationCache {
	return &ClassificationCache{entries: map[string]cachedClassification{}}
}

// WithCache returns a view of the model that reuses records from cache.
// Rules: package25 §32.
func (model *Model) WithCache(cache *ClassificationCache) *Model {
	copied := *model
	copied.cache = cache
	return &copied
}

// cacheKey is the complete canonical identity of one classification.
// Rules: package25 §32.
func (model *Model) cacheKey(request ClassificationRequest, value shape) (string, error) {
	if model.cache == nil {
		return "", nil
	}
	reference, err := model.Ref(request.Convention)
	if err != nil {
		return "", err
	}
	identity, err := reference.Key()
	if err != nil {
		return "", err
	}
	return canonicalJSON(struct {
		Model, Position, Type, Representation string
		Variadic, ForeignReference            bool
	}{identity, string(request.Position.Kind), request.Value.TypeIdentity, value.identity, request.Variadic, request.Value.ForeignReference})
}

func (cache *ClassificationCache) lookup(key string) (ABIArgSpec, *ABIArgSpec, bool) {
	if cache == nil {
		return ABIArgSpec{}, nil, false
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	entry, ok := cache.entries[key]
	if !ok {
		return ABIArgSpec{}, nil, false
	}
	return cloneABIArgSpec(entry.primary), cloneAlternative(entry.alternative), true
}

func (cache *ClassificationCache) store(key string, primary ABIArgSpec, alternative *ABIArgSpec) {
	if cache == nil {
		return
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cache.entries[key] = cachedClassification{primary: cloneABIArgSpec(primary), alternative: cloneAlternative(alternative)}
}

func cloneAlternative(alternative *ABIArgSpec) *ABIArgSpec {
	if alternative == nil {
		return nil
	}
	copied := cloneABIArgSpec(*alternative)
	return &copied
}
