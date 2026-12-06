package core

// MaintenanceRevision identifies the Git commit packaged into a maintenance
// backend. Release builds set it with -ldflags; ordinary builds leave it empty.
var MaintenanceRevision string
