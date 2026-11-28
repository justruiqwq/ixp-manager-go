package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
)

// ---------------------------------------------------------------------------
// Storage helpers (Laravel disks: docstore, docstore_customers, ppp files).
// ---------------------------------------------------------------------------

// storageDir resolves the on-disk root for a docstore kind ("docstore",
// "docstorec") or patch panel port files ("ppp").
func (h *Handler) storageDir(kind string) string {
	base := h.App.BaseDir
	if base == "" {
		base = "."
	}
	switch kind {
	case "docstorec":
		return filepath.Join(base, "storage", "docstore_customers")
	case "ppp":
		return filepath.Join(base, "storage", "files")
	}
	return filepath.Join(base, "storage", "docstore")
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// storeFile writes src under dir with a random 40-hex name (Laravel's
// UploadedFile::store()) and returns the stored name and its sha256.
func storeFile(dir string, src io.Reader) (string, string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", "", err
	}
	for attempt := 0; attempt < 5; attempt++ {
		name, err := randomHex(20)
		if err != nil {
			return "", "", err
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return "", "", err
		}
		hh := sha256.New()
		_, err = io.Copy(io.MultiWriter(f, hh), src)
		f.Close()
		if err != nil {
			_ = os.Remove(f.Name())
			return "", "", err
		}
		return name, hex.EncodeToString(hh.Sum(nil)), nil
	}
	return "", "", fmt.Errorf("could not allocate a unique file name")
}

// pppPath returns the sharded path for a patch panel port file (ppp/x/y/<name>).
func pppPath(base, name string) string {
	if len(name) < 2 {
		return filepath.Join(base, "ppp", name)
	}
	return filepath.Join(base, "ppp", name[0:1], name[1:2], name)
}

// serveStoredFile streams a stored file as a download (Content-Disposition attachment).
func serveStoredFile(w http.ResponseWriter, r *http.Request, path, name string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(name, `"`, `\"`)+`"`)
	http.ServeContent(w, r, name, time.Time{}, f)
	return true
}

// ---------------------------------------------------------------------------
// Docstore (admin, superuser only) — mirrors Docstore\DirectoryController /
// FileController / LogController.
// ---------------------------------------------------------------------------

// DocstoreDirNode is a directory with its subdirectories and files.
type DocstoreDirNode struct {
	models.DocstoreDirectory
	SubDirs []DocstoreDirNode `json:"subdirectories"`
	Files   []docstoreFileRow `json:"files"`
}

// docstoreFileRow is a file with its download counts.
type docstoreFileRow struct {
	models.DocstoreFile
	CreatedByName     string `json:"created_by_name"`
	CreatedByUsername string `json:"created_by_username"`
}

// docstoreVisibleDirs returns the directories a user class may see: a
// directory is included when it (or any descendant) has a file with
// min_privs <= privs (DocstoreDirectory::getHierarchyForUserClass); superusers
// see everything.
func (h *Handler) docstoreVisibleDirs(r *http.Request, privs int) (map[int64][]models.DocstoreDirectory, error) {
	dirs, err := h.App.Store.Docstore.Directories(r.Context())
	if err != nil {
		return nil, err
	}
	children := map[int64][]int64{}
	for i := range dirs {
		children[dirs[i].ParentDirID.Or(0)] = append(children[dirs[i].ParentDirID.Or(0)], dirs[i].ID)
	}
	visible := map[int64]bool{}
	var mark func(id int64) bool
	mark = func(id int64) bool {
		if v, ok := visible[id]; ok {
			return v
		}
		vis := privs == models.AuthSuperuser
		if !vis {
			files, _ := h.App.Store.Docstore.FilesIn(r.Context(), id)
			for i := range files {
				if files[i].MinPrivs <= int64(privs) {
					vis = true
					break
				}
			}
		}
		for _, c := range children[id] {
			if mark(c) {
				vis = true
			}
		}
		visible[id] = vis
		return vis
	}
	out := map[int64][]models.DocstoreDirectory{}
	for _, id := range children[0] {
		mark(id)
	}
	for i := range dirs {
		if visible[dirs[i].ID] {
			out[dirs[i].ParentDirID.Or(0)] = append(out[dirs[i].ParentDirID.Or(0)], dirs[i])
		}
	}
	return out, nil
}

// docstoreFileRows decorates files with the creating user's name.
func (h *Handler) docstoreFileRows(r *http.Request, files []models.DocstoreFile) []docstoreFileRow {
	out := make([]docstoreFileRow, 0, len(files))
	for i := range files {
		row := docstoreFileRow{DocstoreFile: files[i]}
		if files[i].CreatedBy.Valid {
			var u models.User
			if err := h.App.Store.DB().GetContext(r.Context(), &u, "SELECT * FROM user WHERE id = ?", files[i].CreatedBy.Int64); err == nil {
				row.CreatedByName, row.CreatedByUsername = u.Name.String, u.Username.String
			}
		}
		out = append(out, row)
	}
	return out
}

// UIDocstoreList is GET /api/v4/ui/docstore/list?dir={id} — a directory listing
// for the current user (or public). 401 when there is nothing here for them.
func (h *Handler) UIDocstoreList(w http.ResponseWriter, r *http.Request) {
	privs := app.Privs(r.Context())
	dirID := app.Atoi64(r.URL.Query().Get("dir"))
	hier, err := h.docstoreVisibleDirs(r, privs)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dirs := hier[dirID]
	if dirs == nil {
		dirs = []models.DocstoreDirectory{}
	}
	files, err := h.App.Store.Docstore.FilesIn(r.Context(), dirID)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	visible := make([]models.DocstoreFile, 0, len(files))
	for i := range files {
		if files[i].MinPrivs <= int64(privs) {
			visible = append(visible, files[i])
		}
	}
	var dir *models.DocstoreDirectory
	if dirID != 0 {
		if d, err := h.App.Store.Docstore.DirectoryByID(r.Context(), dirID); err == nil {
			dir = d
		}
	}
	// Upstream: only show a folder if there is a file (or folder) there for the user to see.
	allDirs, _ := h.App.Store.Docstore.Directories(r.Context())
	if len(dirs) == 0 && len(visible) == 0 && (len(files) > 0 || dirHasChildren(allDirs, dirID)) {
		if app.UserFrom(r.Context()) == nil {
			app.JSONAbort(w, r, http.StatusUnauthorized, "Unauthorised.")
			return
		}
		app.JSONAbort(w, r, http.StatusUnauthorized, "Nothing for you here. You either need to log in or you do not have sufficient privileges.")
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{
		"dir":   dir,
		"dirs":  dirs,
		"files": h.docstoreFileRows(r, visible),
	}, false)
}

// dirHasChildren reports whether any directory has dirID as its parent.
func dirHasChildren(all []models.DocstoreDirectory, dirID int64) bool {
	for i := range all {
		if all[i].ParentDirID.Or(0) == dirID {
			return true
		}
	}
	return false
}

// UIDocstoreTree is GET /admin/api/v4/docstore/tree — the full hierarchy (superuser).
func (h *Handler) UIDocstoreTree(w http.ResponseWriter, r *http.Request) {
	dirs, err := h.App.Store.Docstore.Directories(r.Context())
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var build func(id int64) []DocstoreDirNode
	build = func(id int64) []DocstoreDirNode {
		out := []DocstoreDirNode{}
		for i := range dirs {
			if dirs[i].ParentDirID.Or(0) != id {
				continue
			}
			files, _ := h.App.Store.Docstore.FilesIn(r.Context(), dirs[i].ID)
			node := DocstoreDirNode{DocstoreDirectory: dirs[i], SubDirs: build(dirs[i].ID), Files: h.docstoreFileRows(r, files)}
			out = append(out, node)
		}
		return out
	}
	rootFiles, _ := h.App.Store.Docstore.FilesIn(r.Context(), 0)
	app.JSON(w, http.StatusOK, map[string]any{
		"root":  DocstoreDirNode{DocstoreDirectory: models.DocstoreDirectory{Name: "Root Directory"}, SubDirs: build(0), Files: h.docstoreFileRows(r, rootFiles)},
		"dirs":  dirs,
		"files": h.docstoreFileRows(r, rootFiles),
	}, false)
}

// UIDocstoreDirStore is POST /admin/api/v4/docstore/dir (create) and
// PUT /admin/api/v4/docstore/dir/{id} (update).
func (h *Handler) UIDocstoreDirStore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		ParentDirID int64  `json:"parent_dir_id"`
	}
	if err := decodeJSON(r, &in); err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	name := strings.TrimSpace(in.Name)
	errs := map[string][]string{}
	if name == "" {
		errs["name"] = []string{"The name field is required."}
	} else if len(name) > 100 {
		errs["name"] = []string{"The name may not be greater than 100 characters."}
	}
	if in.ParentDirID != 0 {
		if _, err := h.App.Store.Docstore.DirectoryByID(r.Context(), in.ParentDirID); err != nil {
			errs["parent_dir_id"] = []string{"The selected parent dir id is invalid."}
		}
	}
	if id := paramInt(r, "id"); id != 0 && in.ParentDirID == id {
		errs["parent_dir_id"] = []string{"A directory cannot be its own parent."}
	}
	if len(errs) > 0 {
		app.ValidationError(w, errs)
		return
	}
	u := app.UserFrom(r.Context())
	id := paramInt(r, "id")
	if id == 0 {
		d := &models.DocstoreDirectory{Name: name, Description: db.StringOrNull(in.Description), ParentDirID: db.Int64OrNull(in.ParentDirID)}
		if err := h.App.Store.Docstore.CreateDirectory(r.Context(), d); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.App.Log.Info(fmt.Sprintf("DocStore: new directory [%d|%s] created by %s", d.ID, d.Name, u.Username.String))
		id = d.ID
	} else {
		d, err := h.App.Store.Docstore.DirectoryByID(r.Context(), id)
		if err != nil {
			app.JSONNotFound(w, r)
			return
		}
		d.Name, d.Description, d.ParentDirID = name, db.StringOrNull(in.Description), db.Int64OrNull(in.ParentDirID)
		if err := h.App.Store.Docstore.UpdateDirectory(r.Context(), d); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.App.Log.Info(fmt.Sprintf("DocStore: directory [%d|%s] edited by %s", d.ID, d.Name, u.Username.String))
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "id": id}, false)
}

// UIDocstoreDirDelete is DELETE /admin/api/v4/docstore/dir/{id} (recursive).
func (h *Handler) UIDocstoreDirDelete(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	id := paramInt(r, "id")
	d, err := h.App.Store.Docstore.DirectoryByID(r.Context(), id)
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	h.App.Log.Info(fmt.Sprintf("DocStore: start recursive deletion of directory [%d|%s] by %s", d.ID, d.Name, u.Username.String))
	h.docstoreRecursiveDelete(r, d)
	h.App.Log.Info(fmt.Sprintf("DocStore: finish recursive deletion of directory [%d|%s] by %s", d.ID, d.Name, u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "parent_dir_id": d.ParentDirID}, false)
}

func (h *Handler) docstoreRecursiveDelete(r *http.Request, d *models.DocstoreDirectory) {
	var sub []models.DocstoreDirectory
	_ = h.App.Store.DB().SelectContext(r.Context(), &sub, "SELECT * FROM docstore_directories WHERE parent_dir_id = ?", d.ID)
	for i := range sub {
		h.docstoreRecursiveDelete(r, &sub[i])
	}
	files, _ := h.App.Store.Docstore.FilesIn(r.Context(), d.ID)
	for i := range files {
		_ = os.Remove(filepath.Join(h.storageDir("docstore"), files[i].Path))
		_ = h.App.Store.Docstore.DeleteFile(r.Context(), files[i].ID)
		h.App.Log.Info(fmt.Sprintf("Docstore: file [%d|%s] deleted", files[i].ID, files[i].Name))
	}
	h.App.Log.Info(fmt.Sprintf("Docstore: directory [%d|%s] deleted", d.ID, d.Name))
	_ = h.App.Store.Docstore.DeleteDirectory(r.Context(), d.ID)
}

// docstoreFileForm is the shared upload/update form (Store/UpdateDocstoreFileRequest).
type docstoreFileForm struct {
	Name                string
	Description         string
	MinPrivs            int64
	DocstoreDirectoryID int64
	PurgeLogs           bool
	Sha256              string
}

// parseDocstoreFileForm validates the multipart/JSON body.
func (h *Handler) parseDocstoreFileForm(w http.ResponseWriter, r *http.Request, requireFile bool) (*docstoreFileForm, error) {
	var in struct {
		Name                string `json:"name"`
		Description         string `json:"description"`
		MinPrivs            int64  `json:"min_privs"`
		DocstoreDirectoryID int64  `json:"docstore_directory_id"`
		PurgeLogs           bool   `json:"purgeLogs"`
		Sha256              string `json:"sha256"`
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		in.Name = r.FormValue("name")
		in.Description = r.FormValue("description")
		in.MinPrivs = app.Atoi64(r.FormValue("min_privs"))
		in.DocstoreDirectoryID = app.Atoi64(r.FormValue("docstore_directory_id"))
		in.PurgeLogs = app.Truthy(r.FormValue("purgeLogs"))
		in.Sha256 = r.FormValue("sha256")
	} else if r.ContentLength > 0 {
		if err := decodeJSON(r, &in); err != nil {
			app.JSONError(w, http.StatusBadRequest, "Invalid request body")
			return nil, err
		}
	}
	errs := map[string][]string{}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		errs["name"] = []string{"The name field is required."}
	} else if len(in.Name) > 100 {
		errs["name"] = []string{"The name may not be greater than 100 characters."}
	}
	switch in.MinPrivs {
	case models.AuthPublic, models.AuthCustUser, models.AuthCustAdmin, models.AuthSuperuser:
	default:
		errs["min_privs"] = []string{"The selected min privs is invalid."}
	}
	if in.DocstoreDirectoryID != 0 {
		if _, err := h.App.Store.Docstore.DirectoryByID(r.Context(), in.DocstoreDirectoryID); err != nil {
			errs["docstore_directory_id"] = []string{"The selected docstore directory id is invalid."}
		}
	}
	_, hdr, ferr := r.FormFile("uploadedFile")
	if ferr != nil && requireFile {
		errs["uploadedFile"] = []string{"Please upload a file."}
	}
	if in.Sha256 != "" && len(in.Sha256) != 64 {
		errs["sha256"] = []string{"The sha256 must be 64 characters."}
	}
	if len(errs) > 0 {
		app.ValidationError(w, errs)
		return nil, fmt.Errorf("validation failed")
	}
	_ = hdr
	return &docstoreFileForm{Name: in.Name, Description: in.Description, MinPrivs: in.MinPrivs, DocstoreDirectoryID: in.DocstoreDirectoryID, PurgeLogs: in.PurgeLogs, Sha256: in.Sha256}, nil
}

// UIDocstoreFileStore is POST /admin/api/v4/docstore/file (upload).
func (h *Handler) UIDocstoreFileStore(w http.ResponseWriter, r *http.Request) {
	in, err := h.parseDocstoreFileForm(w, r, true)
	if err != nil {
		return
	}
	f, _, err := r.FormFile("uploadedFile")
	if err != nil {
		app.ValidationError(w, map[string][]string{"uploadedFile": {"Please upload a file."}})
		return
	}
	defer f.Close()
	stored, sha, err := storeFile(h.storageDir("docstore"), f)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if in.Sha256 != "" && strings.EqualFold(in.Sha256, sha) == false {
		_ = os.Remove(filepath.Join(h.storageDir("docstore"), stored))
		app.ValidationError(w, map[string][]string{"sha256": {"The sha256 does not match the uploaded file."}})
		return
	}
	u := app.UserFrom(r.Context())
	df := &models.DocstoreFile{
		DocstoreDirectoryID: db.Int64OrNull(in.DocstoreDirectoryID), Name: in.Name, Disk: "docstore", Path: stored, Sha256: db.NullStringFrom(sha),
		Description: db.StringOrNull(in.Description), MinPrivs: in.MinPrivs, FileLastUpdated: db.Time{Time: db.Now()}, CreatedBy: db.Int64From(u.ID),
	}
	if err := h.App.Store.Docstore.CreateFile(r.Context(), df); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditCreate(r, "docstore_file", "DocstoreFile", df.ID)
	h.App.Log.Info(fmt.Sprintf("DocStore: file [%d|%s] uploaded by %s", df.ID, df.Name, u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "file": df, "dir": df.DocstoreDirectoryID}, false)
}

// UIDocstoreFileUpdate is PUT /admin/api/v4/docstore/file/{id}.
func (h *Handler) UIDocstoreFileUpdate(w http.ResponseWriter, r *http.Request) {
	df, err := h.App.Store.Docstore.FileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	in, err := h.parseDocstoreFileForm(w, r, false)
	if err != nil {
		return
	}
	u := app.UserFrom(r.Context())
	if f, _, ferr := r.FormFile("uploadedFile"); ferr == nil {
		old := df.Path
		stored, sha, err := storeFile(h.storageDir("docstore"), f)
		f.Close()
		if err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if in.Sha256 != "" && !strings.EqualFold(in.Sha256, sha) {
			_ = os.Remove(filepath.Join(h.storageDir("docstore"), stored))
			app.ValidationError(w, map[string][]string{"sha256": {"The sha256 does not match the uploaded file."}})
			return
		}
		df.Path, df.Sha256, df.FileLastUpdated = stored, db.NullStringFrom(sha), db.Time{Time: db.Now()}
		_ = os.Remove(filepath.Join(h.storageDir("docstore"), old))
	}
	if in.PurgeLogs {
		h.App.Log.Info(fmt.Sprintf("DocStore: all download logs for file [%d|%s] purged by %s", df.ID, df.Name, u.Username.String))
		_ = h.App.Store.Docstore.PurgeLogs(r.Context(), df.ID)
	}
	df.Name, df.Description, df.MinPrivs, df.DocstoreDirectoryID = in.Name, db.StringOrNull(in.Description), in.MinPrivs, db.Int64OrNull(in.DocstoreDirectoryID)
	fileBefore := h.rowAttrs(r.Context(), "docstore_file", df.ID)
	if err := h.App.Store.Docstore.UpdateFile(r.Context(), df); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditUpdate(r, "docstore_file", "DocstoreFile", df.ID, fileBefore)
	h.App.Log.Info(fmt.Sprintf("DocStore: file [%d|%s] edited by %s", df.ID, df.Name, u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "file": df, "dir": df.DocstoreDirectoryID}, false)
}

// UIDocstoreFileDelete is DELETE /admin/api/v4/docstore/file/{id}.
func (h *Handler) UIDocstoreFileDelete(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	df, err := h.App.Store.Docstore.FileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	_ = os.Remove(filepath.Join(h.storageDir("docstore"), df.Path))
	fileBefore := h.rowAttrs(r.Context(), "docstore_file", df.ID)
	_ = h.App.Store.Docstore.DeleteFile(r.Context(), df.ID)
	h.auditDelete(r, "DocstoreFile", df.ID, fileBefore)
	h.App.Log.Info(fmt.Sprintf("DocStore: file [%d|%s] deleted by %s", df.ID, df.Name, u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "dir": df.DocstoreDirectoryID}, false)
}

// UIDocstoreFileInfo is GET /admin/api/v4/docstore/file/info/{id} (Api\V4\Docstore\FileController@info).
func (h *Handler) UIDocstoreFileInfo(w http.ResponseWriter, r *http.Request) {
	df, err := h.App.Store.Docstore.FileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var createdBy any
	if df.CreatedBy.Valid {
		var usr models.User
		if err := h.App.Store.DB().GetContext(r.Context(), &usr, "SELECT * FROM user WHERE id = ?", df.CreatedBy.Int64); err == nil {
			createdBy = usr.Username.String + " (" + usr.Name.String + ")"
		}
	}
	path := filepath.Join(h.storageDir("docstore"), df.Path)
	var lastModified any
	var size int64 = -1
	if st, err := os.Stat(path); err == nil {
		size = st.Size()
		lastModified = st.ModTime().Format("2006-01-02 15:04:05")
	}
	app.JSON(w, http.StatusOK, map[string]any{
		"file_name": df.Name, "created_by": createdBy, "dspath": path, "created_at": df.CreatedAt,
		"last_modified": lastModified, "size": size,
	}, false)
}

// UIDocstoreFileLogs is GET /admin/api/v4/docstore/file/{id}/logs[?unique=1].
func (h *Handler) UIDocstoreFileLogs(w http.ResponseWriter, r *http.Request) {
	df, err := h.App.Store.Docstore.FileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	unique := app.Truthy(r.URL.Query().Get("unique")) || strings.HasSuffix(r.URL.Path, "/unique-logs")
	var logs any
	if unique {
		logs, err = h.App.Store.Docstore.UniqueLogsFor(r.Context(), df.ID)
	} else {
		logs, err = h.App.Store.Docstore.LogsFor(r.Context(), df.ID)
	}
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"file": df, "unique": unique, "logs": logs}, false)
}

// docstoreDownloadPolicy mirrors DocstoreFilePolicy::download/view.
func (h *Handler) docstoreCanAccess(r *http.Request, df *models.DocstoreFile) bool {
	return df.MinPrivs <= int64(app.Privs(r.Context()))
}

// UIDocstoreFileDownload is GET /api/v4/ui/docstore/file/download/{id} (public or logged in).
func (h *Handler) UIDocstoreFileDownload(w http.ResponseWriter, r *http.Request) {
	df, err := h.App.Store.Docstore.FileByID(r.Context(), paramInt(r, "id"))
	if err != nil || !h.docstoreCanAccess(r, df) {
		app.JSONAbort(w, r, http.StatusUnauthorized, "This action is unauthorized.")
		return
	}
	if u := app.UserFrom(r.Context()); u != nil {
		_ = h.App.Store.Docstore.LogDownload(r.Context(), df.ID, u.ID)
	}
	if !serveStoredFile(w, r, filepath.Join(h.storageDir("docstore"), df.Path), df.Name) {
		app.JSONAbort(w, r, http.StatusNotFound, "This file could not be found / downloaded. Please report this error to the support team.")
	}
}

// UIDocstoreFileView is GET /api/v4/ui/docstore/file/view/{id} — inline for .txt/.md,
// otherwise a redirect to the download.
func (h *Handler) UIDocstoreFileView(w http.ResponseWriter, r *http.Request) {
	df, err := h.App.Store.Docstore.FileByID(r.Context(), paramInt(r, "id"))
	if err != nil || !h.docstoreCanAccess(r, df) {
		app.JSONAbort(w, r, http.StatusUnauthorized, "This action is unauthorized.")
		return
	}
	if !df.IsViewable() {
		app.Redirect(w, r, "/api/v4/ui/docstore/file/download/"+fmt.Sprint(df.ID), http.StatusFound)
		return
	}
	if u := app.UserFrom(r.Context()); u != nil {
		_ = h.App.Store.Docstore.LogDownload(r.Context(), df.ID, u.ID)
	}
	content, err := os.ReadFile(filepath.Join(h.storageDir("docstore"), df.Path))
	if err != nil {
		app.JSONAbort(w, r, http.StatusNotFound, "This file could not be found / downloaded. Please report this error to the support team.")
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"file": df, "content": string(content)}, false)
}

// ---------------------------------------------------------------------------
// Per-customer docstore (docstorec) — mirrors DocstoreCustomer\* controllers.
// ---------------------------------------------------------------------------

// docstorecCust resolves the {cust} route parameter.
func (h *Handler) docstorecCust(r *http.Request) (*models.Customer, bool) {
	c, err := h.App.Store.Customers.GetByID(r.Context(), paramInt(r, "cust"))
	if err != nil {
		return nil, false
	}
	return c, true
}

// docstorecCanList: superuser, or a customer user (privs >= AUTH_CUSTUSER) of that customer.
func (h *Handler) docstorecCanList(r *http.Request, custID int64) bool {
	u := app.UserFrom(r.Context())
	if u == nil {
		return false
	}
	return u.IsSuperUser() || (u.Privs() >= models.AuthCustUser && u.CustID.Or(0) == custID)
}

// docstorecVisibleDirs mirrors DocstoreCustomerDirectory::getHierarchyForCustomerAndUserClass.
func (h *Handler) docstorecVisibleDirs(r *http.Request, custID int64, privs int) (map[int64][]models.DocstoreCustomerDirectory, error) {
	dirs, err := h.App.Store.Docstore.CustomerDirectories(r.Context(), custID)
	if err != nil {
		return nil, err
	}
	children := map[int64][]int64{}
	for i := range dirs {
		children[dirs[i].ParentDirID.Or(0)] = append(children[dirs[i].ParentDirID.Or(0)], dirs[i].ID)
	}
	visible := map[int64]bool{}
	var mark func(id int64) bool
	mark = func(id int64) bool {
		if v, ok := visible[id]; ok {
			return v
		}
		vis := privs == models.AuthSuperuser
		if !vis {
			files, _ := h.App.Store.Docstore.CustomerFilesIn(r.Context(), custID, id)
			for i := range files {
				if files[i].MinPrivs <= int64(privs) {
					vis = true
					break
				}
			}
		}
		for _, c := range children[id] {
			if mark(c) {
				vis = true
			}
		}
		visible[id] = vis
		return vis
	}
	for _, id := range children[0] {
		mark(id)
	}
	out := map[int64][]models.DocstoreCustomerDirectory{}
	for i := range dirs {
		if visible[dirs[i].ID] {
			out[dirs[i].ParentDirID.Or(0)] = append(out[dirs[i].ParentDirID.Or(0)], dirs[i])
		}
	}
	return out, nil
}

// UIDocstorecCustomers is GET /admin/api/v4/docstorec/customers.
func (h *Handler) UIDocstorecCustomers(w http.ResponseWriter, r *http.Request) {
	var rows []struct {
		CustID int64 `db:"cust_id" json:"cust_id"`
		Files  int64 `db:"files" json:"files"`
	}
	if err := h.App.Store.DB().SelectContext(r.Context(), &rows, "SELECT cust_id, COUNT(*) AS files FROM docstore_customer_files GROUP BY cust_id ORDER BY cust_id"); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	type item struct {
		CustID    int64  `json:"cust_id"`
		Files     int64  `json:"files"`
		Name      string `json:"name"`
		Shortname string `json:"shortname"`
	}
	out := make([]item, 0, len(rows))
	for _, rw := range rows {
		it := item{CustID: rw.CustID, Files: rw.Files}
		if c, err := h.App.Store.Customers.GetByID(r.Context(), rw.CustID); err == nil {
			it.Name, it.Shortname = c.Name.String, c.Shortname.String
		}
		out = append(out, it)
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UIDocstorecList is GET /admin/api/v4/docstorec/{cust}/list?dir= and
// GET /api/v4/ui/docstorec/{cust}/list?dir=.
func (h *Handler) UIDocstorecList(w http.ResponseWriter, r *http.Request) {
	cust, ok := h.docstorecCust(r)
	if !ok {
		app.JSONNotFound(w, r)
		return
	}
	if !h.docstorecCanList(r, cust.ID) {
		app.JSONAbort(w, r, http.StatusUnauthorized, "This action is unauthorized.")
		return
	}
	u := app.UserFrom(r.Context())
	privs := u.Privs()
	dirID := app.Atoi64(r.URL.Query().Get("dir"))
	hier, err := h.docstorecVisibleDirs(r, cust.ID, privs)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dirs := hier[dirID]
	if dirs == nil {
		dirs = []models.DocstoreCustomerDirectory{}
	}
	files, err := h.App.Store.Docstore.CustomerFilesIn(r.Context(), cust.ID, dirID)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	visible := make([]models.DocstoreCustomerFile, 0, len(files))
	for i := range files {
		if files[i].MinPrivs <= int64(privs) {
			visible = append(visible, files[i])
		}
	}
	var dir *models.DocstoreCustomerDirectory
	if dirID != 0 {
		if d, err := h.App.Store.Docstore.CustomerDirectoryByID(r.Context(), dirID); err == nil && d.CustID == cust.ID {
			dir = d
		}
	}
	pppFiles, _ := h.customerPatchPanelPortFiles(r, cust.ID, u.IsSuperUser())
	ppphFiles := false
	if u.IsSuperUser() {
		ppphFiles, _ = h.customerHasPatchPanelPortHistoryFiles(r, cust.ID)
	}
	app.JSON(w, http.StatusOK, map[string]any{
		"cust":       cust,
		"dir":        dir,
		"dirs":       dirs,
		"files":      visible,
		"ppp_files":  len(pppFiles) > 0,
		"ppph_files": ppphFiles,
	}, false)
}

// docstorecDirForm validates the per-customer directory form (checkForm()).
func (h *Handler) docstorecDirStore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		ParentDirID int64  `json:"parent_dir_id"`
		CustID      int64  `json:"cust_id"`
	}
	if err := decodeJSON(r, &in); err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if in.CustID == 0 {
		in.CustID = paramInt(r, "cust")
	}
	name := strings.TrimSpace(in.Name)
	errs := map[string][]string{}
	if name == "" {
		errs["name"] = []string{"The name field is required."}
	} else if len(name) > 100 {
		errs["name"] = []string{"The name may not be greater than 100 characters."}
	} else if strings.HasPrefix(strings.ToLower(name), "patch panel port") {
		errs["name"] = []string{"\"Patch Panel Port...\" is a reserved name."}
	}
	if in.CustID == 0 {
		errs["cust_id"] = []string{"The cust id field is required."}
	} else if _, err := h.App.Store.Customers.GetByID(r.Context(), in.CustID); err != nil {
		errs["cust_id"] = []string{"Customer is invalid / does not exist."}
	}
	if in.ParentDirID != 0 {
		d, err := h.App.Store.Docstore.CustomerDirectoryByID(r.Context(), in.ParentDirID)
		if err != nil || d.CustID != in.CustID {
			errs["parent_dir_id"] = []string{"Parent directory is invalid / does not exist."}
		}
	}
	if id := paramInt(r, "id"); id != 0 && in.ParentDirID == id {
		errs["parent_dir_id"] = []string{"A directory cannot be its own parent."}
	}
	if len(errs) > 0 {
		app.ValidationError(w, errs)
		return
	}
	u := app.UserFrom(r.Context())
	id := paramInt(r, "id")
	if id == 0 {
		d := &models.DocstoreCustomerDirectory{CustID: in.CustID, Name: name, Description: db.StringOrNull(in.Description), ParentDirID: db.Int64OrNull(in.ParentDirID)}
		if err := h.App.Store.Docstore.CreateCustomerDirectory(r.Context(), d); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.App.Log.Info(fmt.Sprintf("DocStore: new directory [%d|%s] created by %s for the customer [%d]", d.ID, d.Name, u.Username.String, d.CustID))
		id = d.ID
	} else {
		d, err := h.App.Store.Docstore.CustomerDirectoryByID(r.Context(), id)
		if err != nil {
			app.JSONNotFound(w, r)
			return
		}
		d.Name, d.Description, d.ParentDirID = name, db.StringOrNull(in.Description), db.Int64OrNull(in.ParentDirID)
		if err := h.App.Store.Docstore.UpdateCustomerDirectory(r.Context(), d); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.App.Log.Info(fmt.Sprintf("DocStore: customer directory [%d|%s] edited by %s", d.ID, d.Name, u.Username.String))
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "id": id}, false)
}

// UIDocstorecDirStore is POST /admin/api/v4/docstorec/{cust}/dir and PUT /admin/api/v4/docstorec/dir/{id}.
func (h *Handler) UIDocstorecDirStore(w http.ResponseWriter, r *http.Request) {
	h.docstorecDirStore(w, r)
}

// UIDocstorecDirDelete is DELETE /admin/api/v4/docstorec/dir/{id} (recursive).
func (h *Handler) UIDocstorecDirDelete(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	d, err := h.App.Store.Docstore.CustomerDirectoryByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	h.App.Log.Info(fmt.Sprintf("DocStore: start recursive deletion of directory [%d|%s] by %s for the customer [%d]", d.ID, d.Name, u.Username.String, d.CustID))
	h.docstorecRecursiveDelete(r, d)
	h.App.Log.Info(fmt.Sprintf("DocStore: finish recursive deletion of directory [%d|%s] by %s for the customer [%d]", d.ID, d.Name, u.Username.String, d.CustID))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "cust": d.CustID, "parent_dir_id": d.ParentDirID}, false)
}

func (h *Handler) docstorecRecursiveDelete(r *http.Request, d *models.DocstoreCustomerDirectory) {
	var sub []models.DocstoreCustomerDirectory
	_ = h.App.Store.DB().SelectContext(r.Context(), &sub, "SELECT * FROM docstore_customer_directories WHERE parent_dir_id = ?", d.ID)
	for i := range sub {
		h.docstorecRecursiveDelete(r, &sub[i])
	}
	files, _ := h.App.Store.Docstore.CustomerFilesIn(r.Context(), d.CustID, d.ID)
	for i := range files {
		_ = os.Remove(filepath.Join(h.storageDir("docstorec"), files[i].Path))
		_ = h.App.Store.Docstore.DeleteCustomerFile(r.Context(), files[i].ID)
		h.App.Log.Info(fmt.Sprintf("Docstore: file [%d|%s] for the customer [%d] deleted", files[i].ID, files[i].Name, d.CustID))
	}
	h.App.Log.Info(fmt.Sprintf("Docstore: directory [%d|%s] for the customer [%d] deleted", d.ID, d.Name, d.CustID))
	_ = h.App.Store.Docstore.DeleteCustomerDirectory(r.Context(), d.ID)
}

// UIDocstorecPurge is DELETE /admin/api/v4/docstorec/{cust}/dir — delete all
// files and directories of a customer (deleteAllForCustomer).
func (h *Handler) UIDocstorecPurge(w http.ResponseWriter, r *http.Request) {
	cust, ok := h.docstorecCust(r)
	if !ok {
		app.JSONNotFound(w, r)
		return
	}
	dirs, _ := h.App.Store.Docstore.CustomerDirectories(r.Context(), cust.ID)
	for i := range dirs {
		if !dirs[i].ParentDirID.Valid {
			h.docstorecRecursiveDelete(r, &dirs[i])
		}
	}
	// Files at the root that do not belong to a directory.
	files, _ := h.App.Store.Docstore.CustomerFilesIn(r.Context(), cust.ID, 0)
	for i := range files {
		_ = os.Remove(filepath.Join(h.storageDir("docstorec"), files[i].Path))
		_ = h.App.Store.Docstore.DeleteCustomerFile(r.Context(), files[i].ID)
	}
	_ = h.App.Store.Docstore.DeleteCustomerDirectoriesFor(r.Context(), cust.ID)
	app.JSON(w, http.StatusOK, map[string]any{"success": true}, false)
}

// ---------------------------------------------------------------------------
// Per-customer docstore files (DocstoreCustomer\FileController)
// ---------------------------------------------------------------------------

// docstorecFileForm parses the per-customer file form (Store/UpdateDocstoreCustomerFileRequest).
type docstorecFileForm struct {
	Name                        string
	Description                 string
	MinPrivs                    int64
	DocstoreCustomerDirectoryID int64
}

func (h *Handler) parseDocstorecFileForm(w http.ResponseWriter, r *http.Request, custID int64, requireFile bool) (*docstorecFileForm, error) {
	var in struct {
		Name                        string `json:"name"`
		Description                 string `json:"description"`
		MinPrivs                    int64  `json:"min_privs"`
		DocstoreCustomerDirectoryID int64  `json:"docstore_customer_directory_id"`
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		in.Name = r.FormValue("name")
		in.Description = r.FormValue("description")
		in.MinPrivs = app.Atoi64(r.FormValue("min_privs"))
		in.DocstoreCustomerDirectoryID = app.Atoi64(r.FormValue("docstore_customer_directory_id"))
	} else if r.ContentLength > 0 {
		if err := decodeJSON(r, &in); err != nil {
			app.JSONError(w, http.StatusBadRequest, "Invalid request body")
			return nil, err
		}
	}
	errs := map[string][]string{}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		errs["name"] = []string{"The name field is required."}
	} else if len(in.Name) > 100 {
		errs["name"] = []string{"The name may not be greater than 100 characters."}
	}
	switch in.MinPrivs {
	case models.AuthPublic, models.AuthCustUser, models.AuthCustAdmin, models.AuthSuperuser:
	default:
		errs["min_privs"] = []string{"The selected min privs is invalid."}
	}
	if in.DocstoreCustomerDirectoryID != 0 {
		d, err := h.App.Store.Docstore.CustomerDirectoryByID(r.Context(), in.DocstoreCustomerDirectoryID)
		if err != nil || d.CustID != custID {
			errs["docstore_customer_directory_id"] = []string{"The selected docstore customer directory id is invalid."}
		}
	}
	if _, _, ferr := r.FormFile("uploadedFile"); ferr != nil && requireFile {
		errs["uploadedFile"] = []string{"Please upload a file."}
	}
	if len(errs) > 0 {
		app.ValidationError(w, errs)
		return nil, fmt.Errorf("validation failed")
	}
	return &docstorecFileForm{Name: in.Name, Description: in.Description, MinPrivs: in.MinPrivs, DocstoreCustomerDirectoryID: in.DocstoreCustomerDirectoryID}, nil
}

// UIDocstorecFileStore is POST /admin/api/v4/docstorec/{cust}/file (upload).
func (h *Handler) UIDocstorecFileStore(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	cust, ok := h.docstorecCust(r)
	if !ok {
		app.JSONNotFound(w, r)
		return
	}
	in, err := h.parseDocstorecFileForm(w, r, cust.ID, true)
	if err != nil {
		return
	}
	f, _, err := r.FormFile("uploadedFile")
	if err != nil {
		app.ValidationError(w, map[string][]string{"uploadedFile": {"Please upload a file."}})
		return
	}
	defer f.Close()
	stored, sha, err := storeFile(filepath.Join(h.storageDir("docstorec"), fmt.Sprintf("%d", cust.ID)), f)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	df := &models.DocstoreCustomerFile{
		CustID: cust.ID, DocstoreCustomerDirectoryID: db.Int64OrNull(in.DocstoreCustomerDirectoryID), Name: in.Name, Disk: "docstore_customers",
		Path: fmt.Sprintf("%d/%s", cust.ID, stored), Sha256: db.NullStringFrom(sha), Description: db.StringOrNull(in.Description), MinPrivs: in.MinPrivs,
		FileLastUpdated: db.Time{Time: db.Now()}, CreatedBy: db.Int64From(u.ID),
	}
	if err := h.App.Store.Docstore.CreateCustomerFile(r.Context(), df); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditCreate(r, "docstore_customer_file", "DocstoreCustomerFile", df.ID)
	h.App.Log.Info(fmt.Sprintf("DocStore: file [%d|%s] for the customer [%d] uploaded by %s", df.ID, df.Name, cust.ID, u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "file": df, "dir": df.DocstoreCustomerDirectoryID}, false)
}

// UIDocstorecFileUpdate is PUT /admin/api/v4/docstorec/file/{id}.
func (h *Handler) UIDocstorecFileUpdate(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	df, err := h.App.Store.Docstore.CustomerFileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	in, err := h.parseDocstorecFileForm(w, r, df.CustID, false)
	if err != nil {
		return
	}
	if f, _, ferr := r.FormFile("uploadedFile"); ferr == nil {
		old := df.Path
		stored, sha, err := storeFile(filepath.Join(h.storageDir("docstorec"), fmt.Sprintf("%d", df.CustID)), f)
		f.Close()
		if err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		df.Path, df.Sha256, df.FileLastUpdated = fmt.Sprintf("%d/%s", df.CustID, stored), db.NullStringFrom(sha), db.Time{Time: db.Now()}
		_ = os.Remove(filepath.Join(h.storageDir("docstorec"), old))
	}
	df.Name, df.Description, df.MinPrivs, df.DocstoreCustomerDirectoryID = in.Name, db.StringOrNull(in.Description), in.MinPrivs, db.Int64OrNull(in.DocstoreCustomerDirectoryID)
	fileBefore := h.rowAttrs(r.Context(), "docstore_customer_file", df.ID)
	if err := h.App.Store.Docstore.UpdateCustomerFile(r.Context(), df); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditUpdate(r, "docstore_customer_file", "DocstoreCustomerFile", df.ID, fileBefore)
	h.App.Log.Info(fmt.Sprintf("DocStore: customer file [%d|%s] edited by %s", df.ID, df.Name, u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "file": df, "dir": df.DocstoreCustomerDirectoryID}, false)
}

// UIDocstorecFileDelete is DELETE /admin/api/v4/docstorec/file/{id}.
func (h *Handler) UIDocstorecFileDelete(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	df, err := h.App.Store.Docstore.CustomerFileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	_ = os.Remove(filepath.Join(h.storageDir("docstorec"), df.Path))
	fileBefore := h.rowAttrs(r.Context(), "docstore_customer_file", df.ID)
	_ = h.App.Store.Docstore.DeleteCustomerFile(r.Context(), df.ID)
	h.auditDelete(r, "DocstoreCustomerFile", df.ID, fileBefore)
	h.App.Log.Info(fmt.Sprintf("DocStore: customer file [%d|%s] deleted by %s", df.ID, df.Name, u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "cust": df.CustID, "dir": df.DocstoreCustomerDirectoryID}, false)
}

// UIDocstorecFileInfo is GET /admin/api/v4/docstorec/file/info/{id}.
func (h *Handler) UIDocstorecFileInfo(w http.ResponseWriter, r *http.Request) {
	df, err := h.App.Store.Docstore.CustomerFileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var createdBy any
	if df.CreatedBy.Valid {
		var usr models.User
		if err := h.App.Store.DB().GetContext(r.Context(), &usr, "SELECT * FROM user WHERE id = ?", df.CreatedBy.Int64); err == nil {
			createdBy = usr.Username.String + " (" + usr.Name.String + ")"
		}
	}
	path := filepath.Join(h.storageDir("docstorec"), df.Path)
	var lastModified any
	var size int64 = -1
	if st, err := os.Stat(path); err == nil {
		size = st.Size()
		lastModified = st.ModTime().Format("2006-01-02 15:04:05")
	}
	app.JSON(w, http.StatusOK, map[string]any{
		"file_name": df.Name, "created_by": createdBy, "dspath": path, "created_at": df.CreatedAt,
		"last_modified": lastModified, "size": size,
	}, false)
}

// docstorecCanAccess mirrors DocstoreCustomerFilePolicy::download/view.
func (h *Handler) docstorecCanAccess(r *http.Request, df *models.DocstoreCustomerFile) bool {
	u := app.UserFrom(r.Context())
	if u == nil {
		return false
	}
	return u.IsSuperUser() || (df.MinPrivs <= int64(u.Privs()) && u.CustID.Or(0) == df.CustID)
}

// UIDocstorecFileDownload is GET /api/v4/ui/docstorec/{cust}/file/download/{id}.
func (h *Handler) UIDocstorecFileDownload(w http.ResponseWriter, r *http.Request) {
	df, err := h.App.Store.Docstore.CustomerFileByID(r.Context(), paramInt(r, "id"))
	if err != nil || !h.docstorecCanAccess(r, df) {
		app.JSONAbort(w, r, http.StatusUnauthorized, "This action is unauthorized.")
		return
	}
	if !serveStoredFile(w, r, filepath.Join(h.storageDir("docstorec"), df.Path), df.Name) {
		app.JSONAbort(w, r, http.StatusNotFound, "This file could not be found / downloaded. Please report this error to the support team.")
	}
}

// UIDocstorecFileView is GET /api/v4/ui/docstorec/{cust}/file/view/{id}.
func (h *Handler) UIDocstorecFileView(w http.ResponseWriter, r *http.Request) {
	df, err := h.App.Store.Docstore.CustomerFileByID(r.Context(), paramInt(r, "id"))
	if err != nil || !h.docstorecCanAccess(r, df) {
		app.JSONAbort(w, r, http.StatusUnauthorized, "This action is unauthorized.")
		return
	}
	if !df.IsViewable() {
		app.Redirect(w, r, fmt.Sprintf("/api/v4/ui/docstorec/%d/file/download/%d", df.CustID, df.ID), http.StatusFound)
		return
	}
	content, err := os.ReadFile(filepath.Join(h.storageDir("docstorec"), df.Path))
	if err != nil {
		app.JSONAbort(w, r, http.StatusNotFound, "This file could not be found / downloaded. Please report this error to the support team.")
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"file": df, "content": string(content)}, false)
}

// decodeJSON fills v from a JSON body using the struct's json tags verbatim
// (unlike decode(), which normalises snake_case keys to un-tagged fields).
func decodeJSON(r *http.Request, v any) error {
	if r.Body == nil {
		return nil
	}
	return json.NewDecoder(r.Body).Decode(v)
}
