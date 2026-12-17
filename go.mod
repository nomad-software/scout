module github.com/nomad-software/scout

go 1.26.0

require (
	github.com/nomad-software/gokio v0.0.0
	github.com/nomad-software/qute v0.0.0
)

replace (
	github.com/nomad-software/gokio => /mnt/data/Projects/go/gokio
	github.com/nomad-software/qute => /mnt/data/Projects/go/qute
)
