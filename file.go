package gotgbot

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
)

// InputFile (https://core.telegram.org/bots/api#inputfile)
//
// This object represents the contents of a file to be uploaded.
// Must be posted using multipart/form-data in the usual way that files are uploaded via the browser.
type InputFile interface {
	InputFileOrString
	justFiles()
}

// InputFileOrString (https://core.telegram.org/bots/api#inputfile)
//
// This object represents the contents of a file to be uploaded, or a publicly accessible URL to be reused.
// Files must be posted using multipart/form-data in the usual way that files are uploaded via the browser.
type InputFileOrString interface {
	Attach
	getValue() string
}

// Attach is the core interface to attach items to a multipart writer. It gets reused across InputFile, InputMedia, etc.
type Attach interface {
	Attach(name string, w *multipart.Writer) error
}

// seekableAttach is implemented by attachable types which can report whether all of their files can be rewound and
// resent. This is required to safely rebuild request bodies for retries and redirects.
type seekableAttach interface {
	Attach
	seekable() bool
}

// isSeekable returns true if all files attached by a can be rewound and resent.
// Unknown Attach implementations are assumed to not be seekable, since we cannot verify them.
func isSeekable(a Attach) bool {
	if a == nil {
		return true
	}
	if s, ok := a.(seekableAttach); ok {
		return s.seekable()
	}
	return false
}

var (
	// ErrNilFileReader is returned when a nil *FileReader is sent.
	ErrNilFileReader = errors.New("nil FileReader")
	// ErrFileNotResendable is returned when a FileReader with non-seekable data is sent more than once.
	ErrFileNotResendable = errors.New("file has already been read and cannot be resent; use an io.Seeker (e.g. *os.File, *bytes.Reader) to allow resending")
)

var (
	_ seekableAttach    = &FileReader{}
	_ InputFileOrString = &FileReader{}
	_ InputFile         = &FileReader{}
)

type FileReader struct {
	Name string
	Data io.Reader

	value string
	// consumed is set once non-seekable Data has been read, as it cannot be read again.
	consumed bool
}

func (f *FileReader) MarshalJSON() ([]byte, error) {
	return json.Marshal(f.getValue())
}

func (f *FileReader) justFiles() {}

// Attach will handle any requirements to write any files to the multipartwriter.
// If FileReader.Data is nil, nothing happens.
// if FileReader.Data is an io.Seeker, then we seek the start of the file to ensure that the entire thing is sent.
// This also ensures that the request can be seamlessly retried.
// A Seeker interface can be easily obtained by using an *os.File, *bytes.Reader, or *strings.Reader.
// If FileReader.Data is not an io.Seeker, it can only be sent once; attempting to send it again returns an error,
// rather than silently sending an empty file.
func (f *FileReader) Attach(key string, w *multipart.Writer) error {
	if f == nil {
		return fmt.Errorf("%w provided for field %s", ErrNilFileReader, key)
	}

	if f.Data == nil {
		// if no data, this must be a string; nothing to "attach".
		return nil
	}

	fileName := f.Name
	if fileName == "" {
		fileName = key
	}

	part, err := w.CreateFormFile(key, fileName)
	if err != nil {
		return fmt.Errorf("failed to create form file for field %s and fileName %s: %w", key, fileName, err)
	}

	if seeker, ok := f.Data.(io.Seeker); ok {
		// If this is a seeker, then we reset to the start of the file, to ensure retries work as expected.
		_, err := seeker.Seek(0, io.SeekStart)
		if err != nil {
			return fmt.Errorf("failed to seek file for field %s and fileName %s: %w", key, fileName, err)
		}
	} else {
		// Non-seekable data cannot be rewound, so it can only be sent once.
		if f.consumed {
			return fmt.Errorf("field %s and fileName %s: %w", key, fileName, ErrFileNotResendable)
		}
		f.consumed = true
	}

	_, err = io.Copy(part, f.Data)
	if err != nil {
		return fmt.Errorf("failed to copy file contents of field %s to form: %w", key, err)
	}
	f.value = "attach://" + key
	return nil
}

// seekable returns true if the FileReader can be resent; either because it contains no data, or because the data can
// be rewound.
func (f *FileReader) seekable() bool {
	if f == nil || f.Data == nil {
		return true
	}
	_, ok := f.Data.(io.Seeker)
	return ok
}

// getValue returns the file attach reference for the relevant multipart form.
// Make sure to only call getValue after having called Attach(), to ensure any files have been included.
func (f *FileReader) getValue() string {
	if f == nil {
		return ""
	}
	return f.value
}

// InputFileByURL is used to send a file on the internet via a publicly accessible HTTP URL.
func InputFileByURL(url string) InputFileOrString {
	return &FileReader{value: url}
}

// InputFileByID is used to send a file that is already present on telegram's servers, using its telegram file_id.
func InputFileByID(fileID string) InputFileOrString {
	return &FileReader{value: fileID}
}

// InputFileByReader is used to send a file by a reader interface; such as a filehandle from os.Open(), or from a byte
// buffer.
//
// For example:
//
//	f, err := os.Open("some_file.go")
//	if err != nil {
//		return fmt.Errorf("failed to open file: %w", err)
//	}
//
//	m, err := b.SendDocument(<chat_id>, gotgbot.InputFileByReader("source.go", f), nil)
//
// Or
//
//	m, err := b.SendDocument(<chat_id>, gotgbot.InputFileByReader("file.txt", strings.NewReader("Some file contents")), nil)
func InputFileByReader(name string, r io.Reader) InputFile {
	return &FileReader{Name: name, Data: r}
}
