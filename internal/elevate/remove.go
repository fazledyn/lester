package elevate

import "os"

// removeFile deletes Lester's own temporary plan/result files. These live
// in Lester's state directory and never go through the cleanup engine.
func removeFile(p string) error { return os.Remove(p) }
