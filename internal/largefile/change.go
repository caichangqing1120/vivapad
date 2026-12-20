package largefile

// readChangeStamp is a variable so tests can force the degraded (no change
// time) path on any platform; production always uses the native reader.
var readChangeStamp = readChangeStampNative
