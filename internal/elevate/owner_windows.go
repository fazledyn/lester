package elevate

// ChownToInvoker is a no-op on Windows: the elevated copy runs as the same
// account (or an administrator), and files stay readable to the user.
func ChownToInvoker(...string) {}
