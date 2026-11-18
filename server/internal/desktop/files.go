package desktop

// FileCandidate is one match a read_file Job's fuzzy search found when the
// name wasn't unique — задача 46 (документы по образцу): the server must
// ask which one rather than guess.
type FileCandidate struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// FileAllowedExtensions are the only file types read_file/write_file ever
// touch — задача 46 п.1. Both clients (Mac, Windows) enforce this
// independently; it's listed here so the two implementations agree.
var FileAllowedExtensions = []string{"pdf", "docx", "xlsx", "txt", "png", "jpg", "jpeg"}

// FileMaxBytes is read_file's size limit (задача 46 п.1).
const FileMaxBytes = 20 << 20

// FileSearchDirs are the only folders read_file/write_file ever touch —
// never anywhere else on disk. Both clients resolve these relative to the
// signed-in user's home directory (~/Desktop, ~/Documents, ~/Downloads).
var FileSearchDirs = []string{"Desktop", "Documents", "Downloads"}
