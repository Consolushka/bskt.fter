package remote_cache_loader

import (
	"IMP/app/internal/adapters/cached_remote_resource"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	compositelogger "github.com/Consolushka/golang.composite_logger/pkg"
	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLoadLocalFile_DownloadAndReuseCache проверяет сохранение и повторное чтение свежего файла.
func TestLoadLocalFile_DownloadAndReuseCache(t *testing.T) {
	t.Chdir(t.TempDir())

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	resource := cached_remote_resource.NewMockCachedRemoteResource(ctrl)
	resource.EXPECT().LocalFileName().Return("resource.json").AnyTimes()
	resource.EXPECT().GetLifeTime().Return(time.Hour).AnyTimes()
	resource.EXPECT().Load().Return([]int{1, 2, 3}, nil).Times(1)

	got1, err := LoadLocalFile[[]int](resource)
	if err != nil {
		t.Fatalf("unexpected error on first load: %v", err)
	}
	if len(got1) != 3 {
		t.Fatalf("unexpected first result length: %d", len(got1))
	}

	got2, err := LoadLocalFile[[]int](resource)
	if err != nil {
		t.Fatalf("unexpected error on second load: %v", err)
	}
	if len(got2) != 3 {
		t.Fatalf("unexpected second result length: %d", len(got2))
	}
}

// TestLoadLocalFile_ReloadsWhenExpired проверяет обновление просроченного файла.
func TestLoadLocalFile_ReloadsWhenExpired(t *testing.T) {
	t.Chdir(t.TempDir())

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	resource := cached_remote_resource.NewMockCachedRemoteResource(ctrl)
	resource.EXPECT().LocalFileName().Return("expired.json").AnyTimes()
	resource.EXPECT().GetLifeTime().Return(-time.Second).AnyTimes()
	resource.EXPECT().Load().Return(map[string]int{"v": 1}, nil).Times(2)

	_, err := LoadLocalFile[map[string]int](resource)
	if err != nil {
		t.Fatalf("unexpected error on first load: %v", err)
	}
	_, err = LoadLocalFile[map[string]int](resource)
	if err != nil {
		t.Fatalf("unexpected error on second load: %v", err)
	}
}

// TestLoadLocalFile_ReturnsErrorWhenRemoteLoadFails проверяет ошибку обновления при отсутствии кеша.
func TestLoadLocalFile_ReturnsErrorWhenRemoteLoadFails(t *testing.T) {
	t.Chdir(t.TempDir())

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	resource := cached_remote_resource.NewMockCachedRemoteResource(ctrl)
	resource.EXPECT().LocalFileName().Return("failed.json").AnyTimes()
	resource.EXPECT().GetLifeTime().Return(time.Hour).AnyTimes()
	resource.EXPECT().Load().Return(nil, errors.New("remote error")).Times(1)

	_, err := LoadLocalFile[map[string]int](resource)
	if err == nil {
		t.Fatal("expected error when remote load fails and cache file is absent")
	}
}

// TestGetFromLocalStorage_ReturnsErrorOnCorruptedCache проверяет чтение повреждённого файла.
func TestGetFromLocalStorage_ReturnsErrorOnCorruptedCache(t *testing.T) {
	t.Chdir(t.TempDir())

	cacheFile := filepath.Join(localCacheStorageDir, "broken.json")
	if err := os.MkdirAll(localCacheStorageDir, 0755); err != nil {
		t.Fatalf("failed to create cache dir: %v", err)
	}
	if err := os.WriteFile(cacheFile, []byte("not-json"), 0644); err != nil {
		t.Fatalf("failed to create corrupted cache file: %v", err)
	}

	_, err := getFromLocalStorage[map[string]int](cacheFile)
	if err == nil {
		t.Fatal("expected unmarshal error for corrupted cache file")
	}
}

// TestSaveToLocalCacheStorage_ReturnsMarshalError проверяет запись неподдерживаемого типа данных.
func TestSaveToLocalCacheStorage_ReturnsMarshalError(t *testing.T) {
	t.Chdir(t.TempDir())

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	resource := cached_remote_resource.NewMockCachedRemoteResource(ctrl)
	resource.EXPECT().LocalFileName().Return("marshal.json").AnyTimes()
	resource.EXPECT().Load().Return(make(chan int), nil).Times(1)

	err := saveToLocalCacheStorage(resource)
	if err == nil {
		t.Fatal("expected marshal error for unsupported json type")
	}
}

// TestSaveToLocalCacheStorage_ReturnsMkdirAllError проверяет ошибку создания каталога кеша.
func TestSaveToLocalCacheStorage_ReturnsMkdirAllError(t *testing.T) {
	t.Chdir(t.TempDir())

	// Make "tmp" a file to force MkdirAll("tmp/cache") to fail with ENOTDIR.
	if err := os.WriteFile("tmp", []byte("blocking file"), 0644); err != nil {
		t.Fatalf("failed to create blocking file: %v", err)
	}

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	resource := cached_remote_resource.NewMockCachedRemoteResource(ctrl)

	err := saveToLocalCacheStorage(resource)
	if err == nil {
		t.Fatal("expected mkdir error when cache parent path is a file")
	}
}

// TestIsNeedToBeDownload проверяет, когда нужно скачать файл.
func TestIsNeedToBeDownload(t *testing.T) {
	t.Chdir(t.TempDir())

	if !isNeedToBeDownload("missing.json", time.Hour, time.Now()) {
		t.Fatal("expected missing file to require download")
	}

	cacheFile := filepath.Join(localCacheStorageDir, "fresh.json")
	if err := os.MkdirAll(localCacheStorageDir, 0755); err != nil {
		t.Fatalf("failed to create cache dir: %v", err)
	}
	if err := os.WriteFile(cacheFile, []byte("{}"), 0644); err != nil {
		t.Fatalf("failed to write fresh file: %v", err)
	}

	info, err := os.Stat(cacheFile)
	require.NoError(t, err)
	deadline := info.ModTime().Add(time.Hour)
	require.True(t, isNeedToBeDownload(cacheFile, time.Hour, deadline))
	require.True(t, isNeedToBeDownload(cacheFile, time.Hour, deadline.Add(time.Nanosecond)))
	if isNeedToBeDownload(cacheFile, time.Hour, deadline.Add(-time.Nanosecond)) {
		t.Fatal("expected fresh file to skip download")
	}
}

// TestLoadLocalFileProtectsCacheData проверяет ошибки обновления, контекст логгера и чтение прежнего файла.
func TestLoadLocalFileProtectsCacheData(t *testing.T) {
	const private = "private-cache-data"
	decimalBytes := strings.Trim(fmt.Sprintf("%d", []byte(private)), "[]")
	nested := fmt.Errorf("remote data %s: %s", private, decimalBytes)
	const file = "resource.json"
	filePath := localCacheStorageDir + file
	for _, tc := range []struct {
		name      string
		data      any
		loadErr   error
		wantCause error
		wantError string
	}{
		{name: "load", loadErr: nested, wantError: "load cache file " + filePath + ": remote load failed"},
		{name: "timeout", loadErr: fmt.Errorf("%w: %w", nested, context.DeadlineExceeded), wantCause: context.DeadlineExceeded, wantError: "load cache file " + filePath + ": context deadline exceeded"},
		{name: "cancellation", loadErr: fmt.Errorf("%w: %w", nested, context.Canceled), wantCause: context.Canceled, wantError: "load cache file " + filePath + ": context canceled"},
		{name: "marshal", data: rejectingMarshal(private), wantError: "marshal cache file " + filePath + ": JSON encoding failed"},
		{name: "write", data: private, wantError: "write cache file " + filePath + ": "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if tc.name == "write" {
				require.NoError(t, os.MkdirAll(filePath, 0755))
			} else {
				require.NoError(t, os.MkdirAll(localCacheStorageDir, 0755))
				require.NoError(t, os.WriteFile(filePath, []byte(`"old cache"`), 0644))
			}
			recorder := &cacheLogRecorder{}
			compositelogger.Init(recorder)
			t.Cleanup(func() { compositelogger.Init() })
			resource := cached_remote_resource.NewMockCachedRemoteResource(gomock.NewController(t))
			resource.EXPECT().LocalFileName().Return(file).AnyTimes()
			resource.EXPECT().Load().Return(tc.data, tc.loadErr).Times(2)
			resource.EXPECT().GetLifeTime().Return(-time.Hour)

			err := saveToLocalCacheStorage(resource)
			require.Error(t, err)
			assert.NotContains(t, err.Error(), private)
			assert.NotContains(t, err.Error(), decimalBytes)
			require.ErrorContains(t, err, tc.wantError)
			if tc.loadErr != nil {
				require.NotErrorIs(t, err, tc.loadErr)
			}
			if tc.wantCause != nil {
				require.ErrorIs(t, err, tc.wantCause)
			}

			got, err := LoadLocalFile[string](resource)
			require.Empty(t, got)
			require.ErrorContains(t, err, tc.wantError)
			require.NotContains(t, err.Error(), private)
			require.Empty(t, recorder.errors)
			if tc.name != "write" {
				previous, readErr := getFromLocalStorage[string](filePath)
				require.NoError(t, readErr)
				require.Equal(t, "old cache", previous)
			}

		})
	}
}

// TestGetFromLocalStorageProtectsCacheData проверяет ошибку декодирования сохранённого файла.
func TestGetFromLocalStorageProtectsCacheData(t *testing.T) {
	const private = "private-old-cache-data"
	filePath := filepath.Join(t.TempDir(), "resource.json")
	require.NoError(t, os.WriteFile(filePath, []byte(`"`+private+`"`), 0644))

	_, err := getFromLocalStorage[rejectingUnmarshal](filePath)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), private)
	assert.NotContains(t, err.Error(), strings.Trim(fmt.Sprintf("%d", []byte(private)), "[]"))
	require.ErrorContains(t, err, "unmarshal cache file "+filePath)
}

type cacheLogRecorder struct {
	errors []map[string]interface{}
}

// InitLogger подключает запись контекста ошибок для проверок в тесте.
func (r *cacheLogRecorder) InitLogger() compositelogger.Logger { return r }

// Info пропускает информационные сообщения.
func (*cacheLogRecorder) Info(string, map[string]interface{}) {}

// Warn пропускает предупреждения.
func (*cacheLogRecorder) Warn(string, map[string]interface{}) {}

// Error запоминает контекст ошибки, полученный от логгера.
func (r *cacheLogRecorder) Error(_ string, ctx map[string]interface{}) {
	r.errors = append(r.errors, ctx)
}

// Fatal пропускает критические сообщения.
func (*cacheLogRecorder) Fatal(string, map[string]interface{}) {}

type rejectingMarshal string

// MarshalJSON возвращает ошибку, содержащую исходное значение и его байты.
func (value rejectingMarshal) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("could not encode %s: %v", value, []byte(value))
}

type rejectingUnmarshal struct{}

// UnmarshalJSON возвращает ошибку, содержащую исходное значение из файла.
func (*rejectingUnmarshal) UnmarshalJSON(data []byte) error {
	return fmt.Errorf("could not decode %s: %v", data, data)
}
