package main

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Helper to save and restore the global completed state between tests.
func withCleanCompleted(t *testing.T, fn func()) {
	t.Helper()
	old := completed
	completed = Completed{}
	defer func() { completed = old }()
	fn()
}

// --- IsCompleted tests ---

func TestIsCompleted_ReturnsTrueWhenPathInCompletedList(t *testing.T) {
	withCleanCompleted(t, func() {
		completed = Completed{
			CompletedFiles:  []string{"/path/to/file"},
			CompletedInodes: []uint64{},
		}

		result := IsCompleted("/path/to/file", 999)
		assert.True(t, result, "IsCompleted should return true when path is in completed list")
	})
}

func TestIsCompleted_ReturnsTrueWhenInodeInCompletedList(t *testing.T) {
	withCleanCompleted(t, func() {
		completed = Completed{
			CompletedFiles:  []string{},
			CompletedInodes: []uint64{42},
		}

		result := IsCompleted("/some/other/path", 42)
		assert.True(t, result, "IsCompleted should return true when inode is in completed list")
	})
}

func TestIsCompleted_ReturnsFalseWhenNeitherPathNorInodeCompleted(t *testing.T) {
	withCleanCompleted(t, func() {
		completed = Completed{
			CompletedFiles:  []string{"/other/file"},
			CompletedInodes: []uint64{1},
		}

		result := IsCompleted("/new/file", 999)
		assert.False(t, result, "IsCompleted should return false when file is not completed")
	})
}

func TestIsCompleted_CrossRegistersInodeWhenPathFound(t *testing.T) {
	withCleanCompleted(t, func() {
		completed = Completed{
			CompletedFiles:  []string{"/path/to/file"},
			CompletedInodes: []uint64{},
		}

		IsCompleted("/path/to/file", 55)
		assert.Contains(t, completed.CompletedInodes, uint64(55),
			"should add inode to CompletedInodes when path is found")
	})
}

func TestIsCompleted_CrossRegistersPathWhenInodeFound(t *testing.T) {
	withCleanCompleted(t, func() {
		completed = Completed{
			CompletedFiles:  []string{},
			CompletedInodes: []uint64{42},
		}

		IsCompleted("/new/path", 42)
		assert.Contains(t, completed.CompletedFiles, "/new/path",
			"should add path to CompletedFiles when inode is found")
	})
}

// --- restoreBackupFile log message test ---

func TestRestoreBackupFile_LogsRestoringNotBackingUp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "testfile")
	backupPath := path + ".bak"
	content := []byte("original content")
	os.WriteFile(path, content, 0644)
	os.WriteFile(backupPath, content, 0644)

	// Capture log output
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	info, _ := os.Stat(path)
	err := restoreBackupFile(path, info)
	assert.NoError(t, err)

	logOutput := buf.String()
	assert.Contains(t, logOutput, "Restoring", "log should say 'Restoring', not 'Backing up'")
	assert.NotContains(t, logOutput, "Backing up", "log should not say 'Backing up' in restoreBackupFile")
}

// --- Backup file lifecycle tests ---

func TestCreateBackupFile_CreatesBackupWithCorrectContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "testfile")
	content := []byte("hello world backup test")
	os.WriteFile(path, content, 0644)

	info, _ := os.Stat(path)
	hash, err := createBackupFile(path, info)

	assert.NoError(t, err)
	assert.NotNil(t, hash)

	backupContent, err := os.ReadFile(path + ".bak")
	assert.NoError(t, err)
	assert.Equal(t, content, backupContent)
}

func TestDeleteBackupFile_RemovesBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "testfile")
	os.WriteFile(path, []byte("data"), 0644)
	os.WriteFile(path+".bak", []byte("data"), 0644)

	err := deleteBackupFile(path)
	assert.NoError(t, err)

	_, err = os.Stat(path + ".bak")
	assert.True(t, os.IsNotExist(err), "backup file should be deleted")
}

func TestDeleteBackupFile_NoErrorWhenBackupMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nonexistent")

	err := deleteBackupFile(path)
	assert.NoError(t, err, "should not error when backup file does not exist")
}

// --- ShuffleRewriteFile tests ---

func TestShuffleRewriteFile_PreservesFileContent(t *testing.T) {
	sizes := []int{3, 100, BLOCKSIZE, BLOCKSIZE + 10, BLOCKSIZE*2 + 5}
	for _, size := range sizes {
		t.Run(fmt.Sprintf("size_%d", size), func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "testfile")
			original := make([]byte, size)
			rand.Read(original)
			os.WriteFile(path, original, 0644)

			info, _ := os.Stat(path)
			err := ShuffleRewriteFile(path, info)
			assert.NoError(t, err)

			result, _ := os.ReadFile(path)
			assert.Equal(t, original, result, "file content should be preserved after shuffle rewrite")

			// Backup file should have been cleaned up
			_, err = os.Stat(path + ".bak")
			assert.True(t, os.IsNotExist(err), "backup should be cleaned up after successful shuffle")
		})
	}
}

// --- saveCompleted / readCompleted round-trip ---

func TestSaveAndReadCompleted_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(origDir)

	withCleanCompleted(t, func() {
		completed = Completed{
			CompletedFiles:  []string{"/a/b", "/c/d"},
			CompletedInodes: []uint64{100, 200},
		}
		saveCompleted()

		completed = Completed{}
		readCompleted()

		assert.Equal(t, []string{"/a/b", "/c/d"}, completed.CompletedFiles)
		assert.Equal(t, []uint64{100, 200}, completed.CompletedInodes)
	})
}

// --- RewriteFile edge cases ---

func TestRewriteFile_ZeroByteFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty")
	os.WriteFile(path, []byte{}, 0644)

	info, _ := os.Stat(path)
	hash, err := RewriteFile(path, info, false)

	assert.NoError(t, err)
	assert.NotNil(t, hash, "should return a hash even for empty file")
}

func TestRewriteFile_SingleByte(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "onebyte")
	os.WriteFile(path, []byte{0x42}, 0644)

	info, _ := os.Stat(path)
	_, err := RewriteFile(path, info, false)
	assert.NoError(t, err)

	result, _ := os.ReadFile(path)
	assert.Equal(t, []byte{0x42}, result, "single byte should be unchanged after non-shuffle rewrite")
}

func TestRewriteFile_PreservesModTime(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "modtime")
	os.WriteFile(path, []byte("test data"), 0644)

	info, _ := os.Stat(path)
	origModTime := info.ModTime()

	_, err := RewriteFile(path, info, false)
	assert.NoError(t, err)

	newInfo, _ := os.Stat(path)
	assert.Equal(t, origModTime, newInfo.ModTime(), "modification time should be preserved")
}
