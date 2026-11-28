package models

import (
	"ixpm/internal/db"
)

// DocstoreDirectory maps table `docstore_directories`.
type DocstoreDirectory struct {
	ID          int64         `db:"id" json:"id"`
	ParentDirID db.NullInt64  `db:"parent_dir_id" json:"parent_dir_id"`
	Name        string        `db:"name" json:"name"`
	Description db.NullString `db:"description" json:"description"`
	CreatedAt   db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt   db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (DocstoreDirectory) TableName() string { return "docstore_directories" }

// DocstoreFile maps table `docstore_files`.
type DocstoreFile struct {
	ID                  int64         `db:"id" json:"id"`
	DocstoreDirectoryID db.NullInt64  `db:"docstore_directory_id" json:"docstore_directory_id"`
	Name                string        `db:"name" json:"name"`
	Disk                string        `db:"disk" json:"disk"`
	Path                string        `db:"path" json:"path"`
	Sha256              db.NullString `db:"sha256" json:"sha256"`
	Description         db.NullString `db:"description" json:"description"`
	MinPrivs            int64         `db:"min_privs" json:"min_privs"`
	FileLastUpdated     db.Time       `db:"file_last_updated" json:"file_last_updated"`
	CreatedBy           db.NullInt64  `db:"created_by" json:"created_by"`
	CreatedAt           db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt           db.NullTime   `db:"updated_at" json:"updated_at"`

	Directory            *DocstoreDirectory `db:"-" json:"-"`
	DownloadsCount       int64              `db:"downloads_count" json:"downloads_count"`
	UniqueDownloadsCount int64              `db:"unique_downloads_count" json:"unique_downloads_count"`
}

// TableName returns the table name.
func (DocstoreFile) TableName() string { return "docstore_files" }

// ExtensionViewable lists extensions that may be viewed inline.
var ExtensionViewable = []string{".txt", ".md"}

// IsViewable reports whether the file can be displayed inline.
func (f *DocstoreFile) IsViewable() bool { return hasExtension(f.Name, ExtensionViewable) }

// IsEditable reports whether the file can be edited inline.
func (f *DocstoreFile) IsEditable() bool { return hasExtension(f.Name, ExtensionViewable) }

// Extension returns the lowercased file extension.
func (f *DocstoreFile) Extension() string {
	for i := len(f.Name) - 1; i >= 0; i-- {
		if f.Name[i] == '.' {
			return stringLower(f.Name[i:])
		}
	}
	return ""
}

func hasExtension(name string, exts []string) bool {
	e := ""
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' {
			e = stringLower(name[i:])
			break
		}
	}
	for _, x := range exts {
		if e == x {
			return true
		}
	}
	return false
}

func stringLower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 32
		}
	}
	return string(b)
}

// DocstoreLog maps table `docstore_logs`.
type DocstoreLog struct {
	ID             int64        `db:"id" json:"id"`
	DocstoreFileID int64        `db:"docstore_file_id" json:"docstore_file_id"`
	DownloadedBy   db.NullInt64 `db:"downloaded_by" json:"downloaded_by"`
	CreatedAt      db.NullTime  `db:"created_at" json:"created_at"`
	UpdatedAt      db.NullTime  `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (DocstoreLog) TableName() string { return "docstore_logs" }

// DocstoreCustomerDirectory maps table `docstore_customer_directories`.
type DocstoreCustomerDirectory struct {
	ID          int64         `db:"id" json:"id"`
	CustID      int64         `db:"cust_id" json:"cust_id"`
	ParentDirID db.NullInt64  `db:"parent_dir_id" json:"parent_dir_id"`
	Name        string        `db:"name" json:"name"`
	Description db.NullString `db:"description" json:"description"`
	CreatedAt   db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt   db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (DocstoreCustomerDirectory) TableName() string { return "docstore_customer_directories" }

// DocstoreCustomerFile maps table `docstore_customer_files`.
type DocstoreCustomerFile struct {
	ID                          int64         `db:"id" json:"id"`
	CustID                      int64         `db:"cust_id" json:"cust_id"`
	DocstoreCustomerDirectoryID db.NullInt64  `db:"docstore_customer_directory_id" json:"docstore_customer_directory_id"`
	Name                        string        `db:"name" json:"name"`
	Disk                        string        `db:"disk" json:"disk"`
	Path                        string        `db:"path" json:"path"`
	Sha256                      db.NullString `db:"sha256" json:"sha256"`
	Description                 db.NullString `db:"description" json:"description"`
	MinPrivs                    int64         `db:"min_privs" json:"min_privs"`
	FileLastUpdated             db.Time       `db:"file_last_updated" json:"file_last_updated"`
	CreatedBy                   db.NullInt64  `db:"created_by" json:"created_by"`
	CreatedAt                   db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt                   db.NullTime   `db:"updated_at" json:"updated_at"`

	Directory *DocstoreCustomerDirectory `db:"-" json:"-"`
}

// TableName returns the table name.
func (DocstoreCustomerFile) TableName() string { return "docstore_customer_files" }

// IsViewable reports whether the file can be displayed inline.
func (f *DocstoreCustomerFile) IsViewable() bool { return hasExtension(f.Name, ExtensionViewable) }

// IsEditable reports whether the file can be edited inline.
func (f *DocstoreCustomerFile) IsEditable() bool { return hasExtension(f.Name, ExtensionViewable) }

// Extension returns the lowercased file extension.
func (f *DocstoreCustomerFile) Extension() string {
	for i := len(f.Name) - 1; i >= 0; i-- {
		if f.Name[i] == '.' {
			return stringLower(f.Name[i:])
		}
	}
	return ""
}

// Log maps table `log` (database change audit trail).
type Log struct {
	ID        int64        `db:"id" json:"id"`
	UserID    db.NullInt64 `db:"user_id" json:"user_id"`
	Model     string       `db:"model" json:"model"`
	ModelID   db.NullInt64 `db:"model_id" json:"model_id"`
	Action    string       `db:"action" json:"action"`
	Message   string       `db:"message" json:"message"`
	Models    JSON         `db:"models" json:"models"`
	CreatedAt db.NullTime  `db:"created_at" json:"created_at"`
	UpdatedAt db.NullTime  `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (Log) TableName() string { return "log" }

// TaskLastRun maps table `task_last_run`.
type TaskLastRun struct {
	TaskKey    string  `db:"task_key" json:"task_key"`
	Parameters string  `db:"parameters" json:"parameters"`
	LastRunAt  db.Time `db:"last_run_at" json:"last_run_at"`
}

// TableName returns the table name.
func (TaskLastRun) TableName() string { return "task_last_run" }
