package document

import (
	"os"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// foundation is there in the app, but not in a test of this package alone.
var foundation = sync.OnceValue(func() error {
	_, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	return err
})

// replace puts a new file in an old one's place, the way the system's own apps do: it
// keeps the old one's tags, comments and date of creation.
func replace(old, with string) error {
	if foundation() != nil {
		return os.Rename(with, old)
	}
	runtime.LockOSThread() // a pool belongs to its thread
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("release"))
	url := func(path string) objc.ID {
		return objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("fileURLWithFileSystemRepresentation:isDirectory:relativeToURL:"), path, false, objc.ID(0))
	}
	files := objc.ID(objc.GetClass("NSFileManager")).Send(objc.RegisterName("defaultManager"))
	if objc.Send[bool](files, objc.RegisterName("replaceItemAtURL:withItemAtURL:backupItemName:options:resultingItemURL:error:"),
		url(old), url(with), objc.ID(0), uint(0), objc.ID(0), objc.ID(0)) {
		return nil
	}
	return os.Rename(with, old)
}
