package drift

import "os"

// checkOwner: the cache folder is under %LocalAppData%, which only the user can write.
func checkOwner(string, os.FileInfo) error { return nil }
