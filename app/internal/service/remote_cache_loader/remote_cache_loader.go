package remote_cache_loader

import (
	"IMP/app/internal/ports"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	compositelogger "github.com/Consolushka/golang.composite_logger/pkg"
)

// LoadLocalFile читает файл кеша и при необходимости пытается обновить его из удалённого источника.
func LoadLocalFile[T any](resource ports.CachedRemoteResource) (T, error) {
	if isNeedToBeDownload(localCacheStorageDir+resource.LocalFileName(), resource.GetLifeTime()) {
		compositelogger.Info("Need to download resource from remote", map[string]interface{}{
			"resource": resource.LocalFileName(),
		})
		err := saveToLocalCacheStorage(resource)
		if err != nil {
			compositelogger.Error("Could not save resource to local cache", map[string]interface{}{
				"resource": resource.LocalFileName(),
				"error":    err,
			})
		} else {
			compositelogger.Info("Resource was successfully downloaded", map[string]interface{}{
				"resource": resource.LocalFileName(),
			})
		}
	}

	return getFromLocalStorage[T](localCacheStorageDir + resource.LocalFileName())
}

const localCacheStorageDir = "tmp/cache/"

func isNeedToBeDownload(filePath string, exp time.Duration) bool {
	fileInfo, err := os.Stat(filePath)

	if err != nil {
		return true
	}

	return time.Now().After(fileInfo.ModTime().Add(exp))
}

func saveToLocalCacheStorage(resource ports.CachedRemoteResource) error {
	if err := os.MkdirAll(localCacheStorageDir, 0755); err != nil {
		return fmt.Errorf("mkdir %s returned error: %w", localCacheStorageDir, err)
	}

	filePath := localCacheStorageDir + resource.LocalFileName()
	data, err := resource.Load()
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return fmt.Errorf("load cache file %s: %w", filePath, context.DeadlineExceeded)
		case errors.Is(err, context.Canceled):
			return fmt.Errorf("load cache file %s: %w", filePath, context.Canceled)
		default:
			return fmt.Errorf("load cache file %s: remote load failed", filePath)
		}
	}

	jsonData, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshal cache file %s: JSON encoding failed", filePath)
	}

	if err := os.WriteFile(filePath, jsonData, 0644); err != nil {
		return fmt.Errorf("write cache file %s: %w", filePath, err)
	}
	return nil
}

func getFromLocalStorage[T any](filePath string) (T, error) {
	var result T

	data, err := os.ReadFile(filePath)
	if err != nil {
		return result, fmt.Errorf("read file %s: %w", filePath, err)
	}

	if err = json.Unmarshal(data, &result); err != nil {
		return result, fmt.Errorf("unmarshal cache file %s: invalid JSON", filePath)
	}

	return result, nil
}
