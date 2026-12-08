package globalconfig

// closeInheritedFilesOnExec does nothing on Windows, where Go
// passes only the standard handles to the processes it starts.
func closeInheritedFilesOnExec() {}
