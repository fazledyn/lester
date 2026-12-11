package elevate

// Invoker is not needed on Windows: files an elevated copy creates in the
// user's profile stay accessible to the user.
func Invoker() (uid, gid int, ok bool) { return 0, 0, false }
