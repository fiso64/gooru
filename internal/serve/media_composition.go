package serve

import (
	"crypto/rand"

	"gooru.local/internal/filesource"
	"gooru.local/internal/securekey"
)

// newComposedMediaServiceFromConfig is the server composition boundary for
// logical media access. Raw encryption key material is consumed here to build
// the storage capability, then removed before the runtime config reaches media
// feature code.
func newComposedMediaServiceFromConfig(cfg Config) *MediaService {
	resolver, resolverErr := newMediaSourceResolver(cfg)
	return newComposedMediaService(cfg, resolver, resolverErr)
}

// newComposedMediaService constructs the media service from already-resolved
// logical source, derivative-persistence, and thumbnail-access policies. The
// sanitized runtime config deliberately excludes raw encryption key material so
// media feature code cannot acquire the master key through its general-purpose
// config object.
func newComposedMediaService(cfg Config, resolver *filesource.Resolver, resolverErr error) *MediaService {
	if cfg.Encryption.Enabled {
		keepDecodedImagesInMemory()
	}
	store, storeErr := newDerivativeStore(cfg)
	thumbnailGeneration := newThumbnailGenerationPolicy(cfg.Encryption.Enabled)
	thumbnailQualityGeneration := newThumbnailQualityGenerationPolicy(cfg.Encryption.Enabled)
	runtimeCfg := cfg
	runtimeCfg.Encryption.Key = nil
	return &MediaService{
		versionKey:                 newVersionKey(cfg),
		cfg:                        runtimeCfg,
		thumbnailer:                NewMediaThumbnailer(runtimeCfg),
		thumbnailGeneration:        thumbnailGeneration,
		thumbnailQualityGeneration: thumbnailQualityGeneration,
		sourceResolver:             resolver,
		sourceResolverErr:          resolverErr,
		derivatives:                store,
		derivativeStoreErr:         storeErr,
		generationSlots:            newGenerationSlots(derivativeGenerationLimit()),
	}
}

// newVersionKey derives a key that is good for nothing but contentVersion, so
// media feature code still never sees the one that content is encrypted with.
func newVersionKey(cfg Config) []byte {
	if !cfg.Encryption.Enabled {
		return nil
	}
	key, err := securekey.Derive(cfg.Encryption.Key, "gooru/content-version/v1")
	if err != nil {
		// Never a version that can be guessed. This one changes with each start.
		_, _ = rand.Read(key[:])
	}
	return key[:]
}
