package ipc

const (
	CodeUnreadable = "upload_unreadable"
	PageFrames     = "page.frames"
	PageFiles      = "page.files"
	SetFiles       = "files.set"
	// Leave room for multipart headers and other fields.
	MaxUpload = MaxFormBody - (1 << 20)
)

type FrameDoc struct {
	ID     uint64
	Origin string
}

type Files struct {
	Page, Document   uint64
	Origin, Selector string
	Files            []File
}

type File struct {
	Name, Type     string
	Size, Modified int64
}
