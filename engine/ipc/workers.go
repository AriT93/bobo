package ipc

const (
	WorkerNew   = "worker.new"
	WorkerStart = "worker.start"
	WorkerEnd   = "worker.end"
)

type WorkerParams struct {
	URL         string
	Credentials string
}

type WorkerResult struct {
	FetchResult
	Policies []string
	Origin   string
	Self     string
	Secure   bool
}
