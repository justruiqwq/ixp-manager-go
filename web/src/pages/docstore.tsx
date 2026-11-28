import { useState, type ReactNode } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Download, Eye, File as FileIcon, FileText, Folder, FolderOpen, Info, Pencil, Trash2, Upload, Lock } from "lucide-react";
import { toast } from "sonner";
import { api, get, post } from "@/lib/api";
import { PageHeader, EmptyState, StatusBadge, CardSection } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { Checkbox } from "@/components/ui/checkbox";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Skeleton } from "@/components/ui/skeleton";
import { Badge } from "@/components/ui/badge";
import { formatDate, PRIVS_TEXT } from "@/lib/format";
import { useSession } from "@/context/session";
import { t } from "@/i18n";

// ---------------------------------------------------------------------------
// Document store (upstream: docstore/, admin/docstore, docstorec/, admin/docstorec)
// ---------------------------------------------------------------------------

export interface DocstoreDir { id: number; parent_dir_id: number | null; name: string; description: string | null; cust_id?: number }
export interface DocstoreFile {
  id: number; name: string; description: string | null; min_privs: number; sha256: string | null; file_last_updated: string;
  created_by: number | null; created_by_name?: string; created_by_username?: string; downloads_count?: number; unique_downloads_count?: number;
  docstore_directory_id?: number | null; docstore_customer_directory_id?: number | null;
}
export interface DocstoreListing { dir: DocstoreDir | null; dirs: DocstoreDir[]; files: DocstoreFile[]; cust?: { id: number; name: string; shortname: string }; ppp_files?: boolean; ppph_files?: boolean }

const NONE = "__none__";
export const PRIVS_OPTIONS: [string, string][] = [["0", "Public"], ["1", "Customer User"], ["2", "Customer Administrator"], ["3", "Superuser"]];

/** Downloads a stored file through the browser (cookie session). */
export function useDownload() {
  return async (path: string, name?: string) => {
    try {
      const resp = await fetch(path, { credentials: "include" });
      if (!resp.ok) throw new Error(t("Download failed"));
      const blob = await resp.blob();
      const a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = name ?? path.split("/").pop() ?? "file";
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(a.href);
    } catch (e) {
      toast.error((e as Error).message);
    }
  };
}

/** Inline viewer for .txt/.md docstore files. */
export function FileViewer({ path, onClose }: { path: string; onClose: () => void }) {
  const { user } = useSession();
  const { data, isLoading, error } = useQuery<{ file: DocstoreFile; content: string }>({ queryKey: ["docstore-view", path], queryFn: () => get(path) });
  const md = data?.file.name.toLowerCase().endsWith(".md");
  const html = useQuery<{ html: string }>({ queryKey: ["docstore-md", data?.content], queryFn: () => post<{ html: string }>("/api/v4/utils/markdown", { text: data?.content ?? "" }), enabled: !!data && md && !!user });
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 pr-6"><FileText className="size-4" />{data?.file.name ?? t("View")}</DialogTitle>
          <DialogDescription>{data?.file.description ?? t("Stored document")}</DialogDescription>
        </DialogHeader>
        {isLoading && <Skeleton className="h-64 w-full" />}
        {error && <p className="text-sm text-destructive">{t("Could not load the file.")}</p>}
        {data && (
          md ? (
            html.data ? <div className="prose prose-sm max-h-[70vh] overflow-auto dark:prose-invert" dangerouslySetInnerHTML={{ __html: html.data.html }} /> : <pre className="max-h-[70vh] overflow-auto whitespace-pre-wrap rounded-md border bg-muted/40 p-3 text-sm">{data.content}</pre>
          ) : <pre className="max-h-[70vh] overflow-auto whitespace-pre-wrap rounded-md border bg-muted/40 p-3 text-sm font-mono">{data.content}</pre>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** Download / view buttons shared by listings. */
export function FileActions({ file, viewPath, downloadPath, allowView = true }: { file: DocstoreFile; viewPath: string; downloadPath: string; allowView?: boolean }) {
  const dl = useDownload();
  const [viewing, setViewing] = useState(false);
  const viewable = allowView && /\.(txt|md)$/i.test(file.name);
  return (
    <>
      {viewable && <Button variant="ghost" size="icon-sm" title={t("View")} onClick={() => setViewing(true)}><Eye /></Button>}
      <Button variant="ghost" size="icon-sm" title={t("Download")} onClick={() => dl(downloadPath, file.name)}><Download /></Button>
      {viewing && <FileViewer path={viewPath} onClose={() => setViewing(false)} />}
    </>
  );
}

/** Directory + file listing (used by public, customer and admin pages). */
export function FileBrowser({ listing, isLoading, onOpenDir, fileActions, dirActions, basePath }: {
  listing: DocstoreListing | undefined; isLoading?: boolean; basePath: string;
  onOpenDir: (dir: DocstoreDir) => void;
  fileActions: (f: DocstoreFile) => ReactNode;
  dirActions?: (d: DocstoreDir) => ReactNode;
}) {
  const navigate = useNavigate();
  if (isLoading) return <div className="space-y-2"><Skeleton className="h-10 w-full" /><Skeleton className="h-40 w-full" /></div>;
  if (!listing) return null;
  const { dir, dirs, files } = listing;
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-1 text-sm">
        <Button variant="ghost" size="sm" className="px-2" onClick={() => navigate(basePath)}><FolderOpen className="size-4" /> {t("Root")}</Button>
        {dir && (
          <>
            <span className="text-muted-foreground">/</span>
            {dir.parent_dir_id && <Button variant="ghost" size="sm" className="px-2" onClick={() => navigate(`${basePath}?dir=${dir.parent_dir_id}`)}><ArrowLeft className="size-4" />{t("Up")}</Button>}
            <span className="font-medium">{dir.name}</span>
            {dir.description && <span className="text-muted-foreground">— {dir.description}</span>}
          </>
        )}
      </div>
      {dirs.length === 0 && files.length === 0 && <EmptyState title={t("No documents here yet")} description={t("Folders and files will appear once uploaded.")} />}
      {dirs.length > 0 && (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {dirs.map((d) => (
            <button key={d.id} type="button" onClick={() => onOpenDir(d)} className="group flex items-start gap-3 rounded-lg border bg-card p-3 text-left hover:bg-accent">
              <Folder className="mt-0.5 size-5 shrink-0 text-primary" />
              <div className="min-w-0 flex-1">
                <div className="truncate font-medium">{d.name}</div>
                {d.description && <div className="line-clamp-2 text-xs text-muted-foreground">{d.description}</div>}
              </div>
              {dirActions && <span className="flex gap-1" onClick={(e) => e.stopPropagation()}>{dirActions(d)}</span>}
            </button>
          ))}
        </div>
      )}
      {files.length > 0 && (
        <div className="rounded-lg border">
          <Table>
            <TableHeader><TableRow><TableHead>{t("Name")}</TableHead><TableHead>{t("Description")}</TableHead><TableHead className="hidden md:table-cell">{t("Updated")}</TableHead><TableHead className="hidden md:table-cell">{t("Visibility")}</TableHead><TableHead className="hidden sm:table-cell text-right">{t("Downloads")}</TableHead><TableHead className="w-24" /></TableRow></TableHeader>
            <TableBody>
              {files.map((f) => (
                <TableRow key={f.id}>
                  <TableCell className="font-medium"><span className="flex items-center gap-2"><FileIcon className="size-4 text-muted-foreground" />{f.name}</span></TableCell>
                  <TableCell className="max-w-xs truncate text-muted-foreground">{f.description || "—"}</TableCell>
                  <TableCell className="hidden md:table-cell text-muted-foreground">{formatDate(f.file_last_updated, true)}</TableCell>
                  <TableCell className="hidden md:table-cell">{f.min_privs === 0 ? <Badge variant="outline">{t("Public")}</Badge> : <Badge variant="secondary"><Lock className="mr-1 size-3" />{PRIVS_TEXT[f.min_privs] ?? f.min_privs}</Badge>}</TableCell>
                  <TableCell className="hidden sm:table-cell text-right text-muted-foreground">{f.downloads_count ?? "—"}{f.unique_downloads_count !== undefined && f.downloads_count !== f.unique_downloads_count ? <span className="text-xs"> ({f.unique_downloads_count} {t("unique)")}</span> : null}</TableCell>
                  <TableCell className="text-right">{fileActions(f)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </div>
  );
}

/** Public / logged-in document store (upstream /docstore/{dir}). */
export function DocstorePage() {
  const [params] = useSearchParams();
  const dirId = params.get("dir");
  const base = "/docstore";
  const { data, isLoading, error } = useQuery<DocstoreListing>({ queryKey: ["docstore-list", dirId], queryFn: () => get<DocstoreListing>("/api/v4/ui/docstore/list", { dir: dirId ?? undefined }) });
  const navigate = useNavigate();
  const denied = (error as { status?: number })?.status === 401;
  return (
    <>
      <PageHeader title={t("Documents")} description={t("Public documents, member handbooks, policies and templates.")} />
      {denied ? (
        <EmptyState title={t("Nothing for you here")} description={t("You either need to log in or you do not have sufficient privileges.")} action={<Button variant="outline" size="sm" asChild><Link to="/login">{t("Log in")}</Link></Button>} />
      ) : (
        <FileBrowser basePath={base} listing={data} isLoading={isLoading} onOpenDir={(d) => navigate(`${base}?dir=${d.id}`)}
          fileActions={(f) => <FileActions file={f} viewPath={`/api/v4/ui/docstore/file/view/${f.id}`} downloadPath={`/api/v4/ui/docstore/file/download/${f.id}`} />} />
      )}
    </>
  );
}

/** Customer-facing per-customer documents (upstream /docstorec/{cust}). */
export function DocstoreCustomerPage() {
  const { user } = useSession();
  const [params] = useSearchParams();
  const dirId = params.get("dir");
  const custId = Number(user?.customer_id ?? 0);
  const base = "/docstorec";
  const { data, isLoading, error } = useQuery<DocstoreListing>({ queryKey: ["docstorec-list", custId, dirId], queryFn: () => get<DocstoreListing>(`/api/v4/ui/docstorec/${custId}/list`, { dir: dirId ?? undefined }), enabled: custId > 0 });
  const navigate = useNavigate();
  const [tab, setTab] = useState<"docs" | "ppp" | "ppph">("docs");
  if (!custId) return <EmptyState title={t("No customer")} description={t("Your account is not associated with a customer.")} />;
  const listing = data;
  return (
    <>
      <PageHeader title={t("Member documents")} description={listing?.cust ? `Documents for ${listing.cust.name}` : t("Documents shared with your organisation")} actions={data?.ppph_files ? (
        <div className="flex gap-1 rounded-md border p-0.5">
          {(["docs", "ppp", "ppph"] as const).map((tabKey) => <Button key={tabKey} size="sm" variant={tab === tabKey ? "secondary" : "ghost"} className="h-7" onClick={() => setTab(tabKey)}>{tabKey === "docs" ? t("Documents") : tabKey === "ppp" ? t("Cross-connects") : t("History")}</Button>)}
        </div>
      ) : undefined} />
      {(error as { status?: number })?.status === 401 && <EmptyState title={t("Not authorised")} />}
      {tab === "docs" && <FileBrowser basePath={base} listing={listing} isLoading={isLoading} onOpenDir={(d) => navigate(`${base}?dir=${d.id}`)}
        fileActions={(f) => <FileActions file={f} viewPath={`/api/v4/ui/docstorec/${custId}/file/view/${f.id}`} downloadPath={`/api/v4/ui/docstorec/${custId}/file/download/${f.id}`} />} />}
      {tab === "ppp" && <PatchPanelFiles custId={custId} history={false} />}
      {tab === "ppph" && <PatchPanelFiles custId={custId} history />}
    </>
  );
}

export function PatchPanelFiles({ custId, history }: { custId: number; history: boolean }) {
  const { data, isLoading } = useQuery<{ files: (DocstoreFile & { port_name: string; port_id?: number; history_id?: number; ceased_at?: string; uploaded_at?: string; size?: number })[] }>({ queryKey: ["docstorec-ppp", custId, history], queryFn: () => get(`/api/v4/ui/docstorec/${custId}/patch-panel-port-${history ? "history-" : ""}files`) });
  const dl = useDownload();
  return (
    <CardSection title={history ? t("Historical cross-connect files") : t("Cross-connect (patch panel port) files")}>
      {isLoading ? <Skeleton className="h-24 w-full" /> : !data || data.files.length === 0 ? <EmptyState title={t("No files")} /> : (
        <Table>
          <TableHeader><TableRow><TableHead>{t("Port")}</TableHead><TableHead>{t("File")}</TableHead><TableHead className="hidden md:table-cell">{t("Uploaded")}</TableHead><TableHead className="hidden md:table-cell">{t("Size")}</TableHead><TableHead className="w-20" /></TableRow></TableHeader>
          <TableBody>
            {data.files.map((f) => (
              <TableRow key={f.id}>
                <TableCell className="font-medium">{f.port_name}{history && f.ceased_at ? <span className="block text-xs text-muted-foreground">{t("ceased")}{f.ceased_at}</span> : <Link className="block text-xs text-primary hover:underline" to={`/patch-panel-port/${f.port_id}`}>{t("view port")}</Link>}</TableCell>
                <TableCell>{f.name}</TableCell>
                <TableCell className="hidden md:table-cell text-muted-foreground">{formatDate(f.uploaded_at ?? f.file_last_updated, true)}</TableCell>
                <TableCell className="hidden md:table-cell text-muted-foreground">{formatBytesLocal(f.size)}</TableCell>
                <TableCell className="text-right"><Button variant="ghost" size="icon-sm" onClick={() => dl(history ? `/api/v4/ui/patch-panel-port-history-files/${f.id}/download` : `/api/v4/ui/patch-panel-port-files/${f.id}/download`, f.name)}><Download /></Button></TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </CardSection>
  );
}

function formatBytesLocal(bytes: number | null | undefined) {
  if (bytes === null || bytes === undefined) return "—";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1048576) return `${(bytes / 1024).toFixed(1)} kB`;
  if (bytes < 1073741824) return `${(bytes / 1048576).toFixed(2)} MB`;
  return `${(bytes / 1073741824).toFixed(2)} GB`;
}

// ---------------------------------------------------------------------------
// Admin: document store (admin/docstore) and per-customer documents (admin/docstorec)
// ---------------------------------------------------------------------------

export interface UploadFormProps {
  dirs: { id: number; label: string; customer?: boolean }[];
  defaultDir?: number;
  onUploaded: () => void;
  action: (fd: FormData) => Promise<unknown>;
}

/** Upload / edit form for a docstore file. */
export function FileUploadForm({ dirs, defaultDir, onUploaded, action, editing }: UploadFormProps & { editing?: DocstoreFile }) {
  const qc = useQueryClient();
  const [name, setName] = useState(editing?.name ?? "");
  const [description, setDescription] = useState(editing?.description ?? "");
  const [minPrivs, setMinPrivs] = useState(String(editing?.min_privs ?? 3));
  const [dir, setDir] = useState(String(editing?.docstore_directory_id ?? editing?.docstore_customer_directory_id ?? defaultDir ?? NONE));
  const [file, setFile] = useState<File | null>(null);
  const [purge, setPurge] = useState(false);
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editing && !file) { toast.error(t("Please choose a file to upload.")); return; }
    const fd = new FormData();
    if (file) fd.append("uploadedFile", file);
    fd.append("name", name);
    fd.append("description", description);
    fd.append("min_privs", minPrivs);
    fd.append(dir === NONE ? "docstore_directory_id" : (dirs.some((d) => d.customer) ? "docstore_customer_directory_id" : "docstore_directory_id"), dir === NONE ? "" : dir);
    if (editing && purge) fd.append("purgeLogs", "1");
    setBusy(true);
    try {
      await action(fd);
      toast.success(editing ? t("File updated") : t("File uploaded"));
      qc.invalidateQueries({ queryKey: ["docstore"] });
      qc.invalidateQueries({ queryKey: ["docstore-list"] });
      qc.invalidateQueries({ queryKey: ["docstorec-list"] });
      onUploaded();
    } catch (err) {
      toast.error((err as Error).message || t("Upload failed"));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form onSubmit={submit} className="space-y-4">
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="space-y-1.5 sm:col-span-2"><Label>{t("File *")}</Label><Input aria-label={t("File *")} type="file" onChange={(e) => setFile(e.target.files?.[0] ?? null)} required={!editing} /></div>
        <div className="space-y-1.5"><Label>{t("Name *")}</Label><Input aria-label={t("Name *")} value={name} onChange={(e) => setName(e.target.value)} required maxLength={100} /></div>
        <div className="space-y-1.5"><Label>{t("Directory")}</Label>
          <Select value={dir} onValueChange={setDir}><SelectTrigger aria-label={t("Directory")} className="bg-background"><SelectValue /></SelectTrigger><SelectContent><SelectItem value={NONE}>{t("Root directory")}</SelectItem>{dirs.map((d) => <SelectItem key={d.id} value={String(d.id)}>{d.label}</SelectItem>)}</SelectContent></Select>
        </div>
        <div className="space-y-1.5 sm:col-span-2"><Label>{t("Description")}</Label><Textarea rows={2} value={description} onChange={(e) => setDescription(e.target.value)} /></div>
        <div className="space-y-1.5"><Label>{t("Minimum privilege to view *")}</Label>
          <Select value={minPrivs} onValueChange={setMinPrivs}><SelectTrigger aria-label={t("Minimum privilege to view *")} className="bg-background w-64"><SelectValue /></SelectTrigger><SelectContent>{PRIVS_OPTIONS.map(([v, l]) => <SelectItem key={v} value={v}>{l}</SelectItem>)}</SelectContent></Select>
        </div>
        {editing && <div className="flex items-center gap-2 pt-6"><Checkbox id="purge" checked={purge} onCheckedChange={(v) => setPurge(!!v)} /><Label htmlFor="purge">{t("Purge download logs")}</Label></div>}
      </div>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onUploaded} disabled={busy}>{t("Cancel")}</Button>
        <Button type="submit" size="sm" disabled={busy}><Upload />{editing ? t("Save") : t("Upload")}</Button>
      </div>
    </form>
  );
}

/** Create / edit directory form. */
export function DirForm({ initial, parents, action, onDone, reservedPrefix }: { initial?: Partial<DocstoreDir>; parents: { id: number; label: string }[]; action: (body: Record<string, unknown>) => Promise<unknown>; onDone: () => void; reservedPrefix?: boolean }) {
  const qc = useQueryClient();
  const [name, setName] = useState(initial?.name ?? "");
  const [description, setDescription] = useState(initial?.description ?? "");
  const [parent, setParent] = useState(String(initial?.parent_dir_id ?? NONE));
  const [busy, setBusy] = useState(false);
  const [errs, setErrs] = useState<Record<string, string[]>>();
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErrs(undefined);
    try {
      await action({ name, description, parent_dir_id: parent === NONE ? 0 : Number(parent) });
      toast.success(initial?.id ? t("Directory updated") : t("Directory created"));
      qc.invalidateQueries({ queryKey: ["docstore"] });
      qc.invalidateQueries({ queryKey: ["docstore-list"] });
      qc.invalidateQueries({ queryKey: ["docstorec-list"] });
      onDone();
    } catch (err) {
      const body = (err as { body?: { errors?: Record<string, string[]> } }).body;
      setErrs(body?.errors);
      toast.error((err as Error).message || t("Failed"));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form onSubmit={submit} className="space-y-4">
      {errs && <ul className="list-disc pl-5 text-sm text-destructive">{Object.values(errs).flat().map((m, i) => <li key={i}>{m}</li>)}</ul>}
      <div className="space-y-1.5"><Label>{t("Name *")}</Label><Input aria-label={t("Name *")} value={name} onChange={(e) => setName(e.target.value)} required maxLength={100} />{reservedPrefix && <p className="text-xs text-muted-foreground">{t("\"Patch Panel Port…\" is a reserved name.")}</p>}</div>
      <div className="space-y-1.5"><Label>{t("Description")}</Label><Textarea aria-label={t("Description")} rows={2} value={description} onChange={(e) => setDescription(e.target.value)} /></div>
      <div className="space-y-1.5"><Label>{t("Parent directory")}</Label>
        <Select value={parent} onValueChange={setParent}><SelectTrigger aria-label={t("Parent directory")} className="bg-background"><SelectValue /></SelectTrigger><SelectContent><SelectItem value={NONE}>{t("Root directory")}</SelectItem>{parents.map((p) => <SelectItem key={p.id} value={String(p.id)}>{p.label}</SelectItem>)}</SelectContent></Select>
      </div>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onDone} disabled={busy}>{t("Cancel")}</Button>
        <Button type="submit" size="sm" disabled={busy}>{t("Save")}</Button>
      </div>
    </form>
  );
}

/** Download logs for a file (admin). */
export function FileLogs({ path, name, onClose }: { path: string; name: string; onClose: () => void }) {
  const [unique, setUnique] = useState(false);
  const { data, isLoading } = useQuery<{ logs: { id: number; downloaded_by: number | null; username: string | null; name: string | null; created_at: string; downloads?: number; last_downloaded?: string; first_downloaded?: string }[] }>({ queryKey: ["docstore-logs", path, unique], queryFn: () => get(unique ? `${path}/unique-logs` : `${path}/logs`) });
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader><DialogTitle>{t("Downloads —")}{name}</DialogTitle><DialogDescription className="flex items-center gap-3"><label className="flex items-center gap-2 text-sm"><Checkbox checked={unique} onCheckedChange={(v) => setUnique(!!v)} />{t("Unique users only")}</label></DialogDescription></DialogHeader>
        {isLoading ? <Skeleton className="h-40 w-full" /> : !data || data.logs.length === 0 ? <EmptyState title={t("No downloads yet")} /> : (
          <Table>
            <TableHeader><TableRow><TableHead>{t("User")}</TableHead>{unique ? <><TableHead>{t("Downloads")}</TableHead><TableHead>{t("First")}</TableHead><TableHead>{t("Last")}</TableHead></> : <TableHead>{t("When")}</TableHead>}</TableRow></TableHeader>
            <TableBody>
              {data.logs.map((l) => (
                <TableRow key={l.id}>
                  <TableCell>{l.name && l.name !== l.username ? `${l.name} (${l.username ?? t("anonymous")})` : l.username ?? t("Anonymous / public")}</TableCell>
                  {unique ? <><TableCell>{l.downloads}</TableCell><TableCell className="text-muted-foreground">{formatDate(l.first_downloaded, true)}</TableCell><TableCell className="text-muted-foreground">{formatDate(l.last_downloaded, true)}</TableCell></> : <TableCell className="text-muted-foreground">{formatDate(l.created_at, true)}</TableCell>}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** Admin document store page (upstream admin/docstore). */
export function AdminDocstorePage() {
  const [params, setParams] = useSearchParams();
  const dirId = Number(params.get("dir") ?? 0);
  const tree = useQuery<{ root: { subdirectories: { id: number; name: string }[]; files: DocstoreFile[] }; dirs: DocstoreDir[] }>({ queryKey: ["docstore", "tree"], queryFn: () => get("/admin/api/v4/docstore/tree") });
  const listing = useQuery<DocstoreListing>({ queryKey: ["docstore-list", String(dirId)], queryFn: () => get<DocstoreListing>("/api/v4/ui/docstore/list", { dir: dirId || undefined }) });
  const dirs = tree.data?.dirs ?? [];
  const [dirDialog, setDirDialog] = useState<{ mode: "new" | "edit"; dir?: DocstoreDir } | null>(null);
  const [upload, setUpload] = useState(false);
  const [editFile, setEditFile] = useState<DocstoreFile | null>(null);
  const [logs, setLogs] = useState<DocstoreFile | null>(null);
  const [info, setInfo] = useState<DocstoreFile | null>(null);
  const qc = useQueryClient();

  const flatDirs = (all: DocstoreDir[], parent = 0, depth = 0, out: { id: number; label: string }[] = []): { id: number; label: string }[] => {
    for (const d of all.filter((x) => (x.parent_dir_id ?? 0) === parent)) {
      out.push({ id: d.id, label: `${" ".repeat(depth * 4)}- ${d.name}` });
      flatDirs(all, d.id, depth + 1, out);
    }
    return out;
  };
  const dirOptions = flatDirs(dirs);
  const children = dirs.filter((d) => (d.parent_dir_id ?? 0) === dirId);
  const current = dirs.find((d) => d.id === dirId) ?? null;

  const deleteDir = async (d: DocstoreDir) => {
    if (!confirm(`Recursively delete directory "${d.name}" and all of its contents?`)) return;
    try {
      await api(`/admin/api/v4/docstore/dir/${d.id}`, { method: "DELETE" });
      toast.success(t("Directory deleted"));
      qc.invalidateQueries({ queryKey: ["docstore"] });
      qc.invalidateQueries({ queryKey: ["docstore-list"] });
      if (dirId === d.id) setParams({});
    } catch (e) { toast.error((e as Error).message); }
  };
  const deleteFile = async (f: DocstoreFile) => {
    if (!confirm(`Delete file "${f.name}"?`)) return;
    try {
      await api(`/admin/api/v4/docstore/file/${f.id}`, { method: "DELETE" });
      toast.success(t("File deleted"));
      qc.invalidateQueries({ queryKey: ["docstore"] });
      qc.invalidateQueries({ queryKey: ["docstore-list"] });
    } catch (e) { toast.error((e as Error).message); }
  };

  return (
    <>
      <PageHeader title={t("Document store")} description={t("Documents visible to members and (optionally) the public.")} actions={<>
        <Button variant="outline" size="sm" onClick={() => setDirDialog({ mode: "new" })}>{t("New folder")}</Button>
        <Button size="sm" onClick={() => setUpload(true)}><Upload />{t("Upload file")}</Button>
      </>} />
      <div className="grid gap-4 lg:grid-cols-[280px_1fr]">
        <CardSection title={t("Folders")} className="self-start">
          <nav className="space-y-0.5 text-sm">
            <button type="button" onClick={() => setParams({})} className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 hover:bg-accent ${dirId === 0 ? "bg-accent font-medium" : ""}`}><FolderOpen className="size-4" /> {t("Root")}</button>
            {dirOptions.map((d) => (
              <button key={d.id} type="button" onClick={() => setParams({ dir: String(d.id) })} className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left hover:bg-accent ${dirId === d.id ? "bg-accent font-medium" : ""}`}><Folder className="size-4 shrink-0" /><span className="truncate">{d.label}</span></button>
            ))}
          </nav>
        </CardSection>
        <div className="space-y-4">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-lg font-semibold">{current ? current.name : t("Root directory")}</h2>
            {current && <StatusBadge tone="secondary">{current.description ?? t("no description")}</StatusBadge>}
            {current && <Button variant="ghost" size="icon-sm" title={t("Edit folder")} onClick={() => setDirDialog({ mode: "edit", dir: current })}><Pencil /></Button>}
            {current && <Button variant="ghost" size="icon-sm" title={t("Delete folder")} className="text-destructive" onClick={() => deleteDir(current)}><Trash2 /></Button>}
          </div>
          <FileBrowser basePath="/admin/docstore" listing={{ dir: current, dirs: children, files: listing.data?.files ?? [] }} isLoading={listing.isLoading}
            onOpenDir={(d) => setParams({ dir: String(d.id) })}
            dirActions={(d) => <><Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => setDirDialog({ mode: "edit", dir: d })}><Pencil /></Button><Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => deleteDir(d)}><Trash2 /></Button></>}
            fileActions={(f) => <>
              <Button variant="ghost" size="icon-sm" title={t("Info")} onClick={() => setInfo(f)}><Info /></Button>
              <Button variant="ghost" size="icon-sm" title={t("Download logs")} onClick={() => setLogs(f)}><FileText /></Button>
              <Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => setEditFile(f)}><Pencil /></Button>
              <FileActions file={f} viewPath={`/api/v4/ui/docstore/file/view/${f.id}`} downloadPath={`/api/v4/ui/docstore/file/download/${f.id}`} />
              <Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => deleteFile(f)}><Trash2 /></Button>
            </>} />
        </div>
      </div>

      <Dialog open={!!dirDialog} onOpenChange={(o) => !o && setDirDialog(null)}>
        <DialogContent>
          <DialogHeader><DialogTitle>{dirDialog?.mode === "edit" ? t("Edit folder") : t("New folder")}</DialogTitle></DialogHeader>
          {dirDialog && <DirForm key={dirDialog.dir?.id ?? "new"} initial={dirDialog.dir ?? { parent_dir_id: dirId || undefined }} parents={dirOptions}
            action={(body) => dirDialog.mode === "edit" ? api(`/admin/api/v4/docstore/dir/${dirDialog.dir!.id}`, { method: "PUT", body }) : post("/admin/api/v4/docstore/dir", body)}
            onDone={() => setDirDialog(null)} />}
        </DialogContent>
      </Dialog>
      <Dialog open={upload || !!editFile} onOpenChange={(o) => !o && (setUpload(false), setEditFile(null))}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader><DialogTitle>{editFile ? `Edit ${editFile.name}` : t("Upload file")}</DialogTitle><DialogDescription>{t("Files are stored on the server; the minimum privilege controls who can download it.")}</DialogDescription></DialogHeader>
          <FileUploadForm dirs={dirOptions} defaultDir={dirId || undefined} editing={editFile ?? undefined} onUploaded={() => (setUpload(false), setEditFile(null))}
            action={(fd) => editFile ? api(`/admin/api/v4/docstore/file/${editFile.id}`, { method: "PUT", body: fd }) : api("/admin/api/v4/docstore/file", { method: "POST", body: fd })} />
        </DialogContent>
      </Dialog>
      <Dialog open={!!logs} onOpenChange={(o) => !o && setLogs(null)}>
        <DialogContent className="sm:max-w-2xl">{logs && <FileLogs path={`/admin/api/v4/docstore/file/${logs.id}`} name={logs.name} onClose={() => setLogs(null)} />}</DialogContent>
      </Dialog>
      <Dialog open={!!info} onOpenChange={(o) => !o && setInfo(null)}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader><DialogTitle>{t("File information")}</DialogTitle></DialogHeader>
          {info && <FileInfo path={`/admin/api/v4/docstore/file/info/${info.id}`} />}
        </DialogContent>
      </Dialog>
    </>
  );
}

export function FileInfo({ path }: { path: string }) {
  const { data, isLoading } = useQuery<{ file_name: string; created_by: string | null; dspath: string; created_at: string; last_modified: string | null; size: number }>({ queryKey: ["docstore-info", path], queryFn: () => get(path) });
  if (isLoading || !data) return <Skeleton className="h-24 w-full" />;
  return (
    <dl className="grid grid-cols-[10rem_1fr] gap-x-4 gap-y-2 text-sm">
      <dt className="text-muted-foreground">{t("Name")}</dt><dd className="break-all">{data.file_name}</dd>
      <dt className="text-muted-foreground">{t("Uploaded by")}</dt><dd>{data.created_by ?? "—"}</dd>
      <dt className="text-muted-foreground">{t("Created")}</dt><dd>{formatDate(data.created_at, true)}</dd>
      <dt className="text-muted-foreground">{t("Last modified")}</dt><dd>{data.last_modified ?? "—"}</dd>
      <dt className="text-muted-foreground">{t("Size")}</dt><dd>{formatBytesLocal(data.size)}</dd>
      <dt className="text-muted-foreground">{t("Stored at")}</dt><dd className="break-all font-mono text-xs">{data.dspath}</dd>
    </dl>
  );
}

/** Admin per-customer documents (upstream admin/docstorec/{cust}). */
export function AdminDocstoreCustomersPage() {
  const { data, isLoading } = useQuery<{ cust_id: number; name: string; shortname: string; files: number }[]>({ queryKey: ["docstorec-customers"], queryFn: () => get("/admin/api/v4/docstorec/customers") });
  return (
    <>
      <PageHeader title={t("Per-member documents")} description={t("Documents shared with a single member (visible to that member's users in their Documents area).")} />
      {isLoading ? <Skeleton className="h-40 w-full" /> : !data || data.length === 0 ? <EmptyState title={t("No members have documents yet")} description={t("Open a member from the Customers list to add documents.")} /> : (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {data.map((c) => <Link key={c.cust_id} to={`/admin/docstorec/${c.cust_id}`} className="flex items-center justify-between rounded-lg border bg-card p-4 hover:bg-accent"><div><div className="font-medium">{c.name}</div><div className="text-xs text-muted-foreground">{c.shortname}</div></div><Badge variant="secondary">{c.files} {"file"}{c.files === 1 ? "" : t("s")}</Badge></Link>)}
        </div>
      )}
    </>
  );
}

export function AdminDocstoreCustomerPage() {
  const { cust } = useParams();
  const custId = Number(cust);
  const [params, setParams] = useSearchParams();
  const dirId = Number(params.get("dir") ?? 0);
  const qc = useQueryClient();
  const listing = useQuery<DocstoreListing>({ queryKey: ["docstorec-list", custId, dirId], queryFn: () => get<DocstoreListing>(`/api/v4/ui/docstorec/${custId}/list`, { dir: dirId || undefined }), enabled: custId > 0 });
  const [dirDialog, setDirDialog] = useState<{ mode: "new" | "edit"; dir?: DocstoreDir } | null>(null);
  const [upload, setUpload] = useState(false);
  const [editFile, setEditFile] = useState<DocstoreFile | null>(null);
  const [info, setInfo] = useState<DocstoreFile | null>(null);
  const [tab, setTab] = useState<"docs" | "ppp" | "ppph">("docs");
  const hierarchy = useQuery<DocstoreDir[]>({ queryKey: ["docstorec-hierarchy", custId, dirId], queryFn: async () => {
    // Walk the hierarchy breadth-first to collect every directory of the customer.
    const out: DocstoreDir[] = [];
    const queue: number[] = [0];
    while (queue.length) {
      const d = queue.shift()!;
      const l = await get<DocstoreListing>(`/api/v4/ui/docstorec/${custId}/list`, { dir: d || undefined });
      for (const x of l.dirs) { out.push(x); queue.push(x.id); }
    }
    return out;
  } });

  const flatDirs = (all: DocstoreDir[], parent = 0, depth = 0, out: { id: number; label: string }[] = []): { id: number; label: string }[] => {
    for (const d of all.filter((x) => (x.parent_dir_id ?? 0) === parent)) {
      out.push({ id: d.id, label: `${" ".repeat(depth * 4)}- ${d.name}` });
      flatDirs(all, d.id, depth + 1, out);
    }
    return out;
  };
  const dirOptions = flatDirs(hierarchy.data ?? []);
  const refresh = () => { qc.invalidateQueries({ queryKey: ["docstorec-list"] }); qc.invalidateQueries({ queryKey: ["docstorec-hierarchy"] }); qc.invalidateQueries({ queryKey: ["docstorec-customers"] }); };
  const deleteDir = async (d: DocstoreDir) => {
    if (!confirm(`Recursively delete directory "${d.name}"?`)) return;
    try { await api(`/admin/api/v4/docstorec/dir/${d.id}`, { method: "DELETE" }); toast.success(t("Directory deleted")); refresh(); if (dirId === d.id) setParams({}); } catch (e) { toast.error((e as Error).message); }
  };
  const deleteFile = async (f: DocstoreFile) => {
    if (!confirm(`Delete file "${f.name}"?`)) return;
    try { await api(`/admin/api/v4/docstorec/file/${f.id}`, { method: "DELETE" }); toast.success(t("File deleted")); refresh(); } catch (e) { toast.error((e as Error).message); }
  };
  const purge = async () => {
    if (!confirm(t("Delete ALL documents and folders for this member?"))) return;
    try { await api(`/admin/api/v4/docstorec/${custId}/dir`, { method: "DELETE" }); toast.success(t("Purged")); refresh(); setParams({}); } catch (e) { toast.error((e as Error).message); }
  };

  return (
    <>
      <PageHeader title={listing.data?.cust ? `Documents for ${listing.data.cust.name}` : t("Member documents")} breadcrumbs={[{ label: t("Member documents"), href: "/admin/docstorec" }, { label: listing.data?.cust?.shortname ?? "" }]}
        actions={<>
          <Button variant="outline" size="sm" asChild><Link to={`/admin/customers/${custId}`}>{t("Customer")}</Link></Button>
          <Button variant="outline" size="sm" onClick={purge} className="text-destructive"><Trash2 />{t("Purge all")}</Button>
          <Button variant="outline" size="sm" onClick={() => setDirDialog({ mode: "new" })}>{t("New folder")}</Button>
          <Button size="sm" onClick={() => setUpload(true)}><Upload />{t("Upload file")}</Button>
        </>} />
      {listing.data?.ppph_files && (
        <div className="mb-3 flex gap-1 rounded-md border p-0.5 w-fit">
          {(["docs", "ppp", "ppph"] as const).map((tabKey) => <Button key={tabKey} size="sm" variant={tab === tabKey ? "secondary" : "ghost"} className="h-7" onClick={() => setTab(tabKey)}>{tabKey === "docs" ? t("Documents") : tabKey === "ppp" ? t("Cross-connect files") : t("Historical cross-connect files")}</Button>)}
        </div>
      )}
      {tab === "docs" && (
        <FileBrowser basePath={`/admin/docstorec/${custId}`} listing={{ dir: listing.data?.dir ?? null, dirs: listing.data?.dirs ?? [], files: listing.data?.files ?? [] }} isLoading={listing.isLoading}
          onOpenDir={(d) => setParams({ dir: String(d.id) })}
          dirActions={(d) => <><Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => setDirDialog({ mode: "edit", dir: d })}><Pencil /></Button><Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => deleteDir(d)}><Trash2 /></Button></>}
          fileActions={(f) => <>
            <Button variant="ghost" size="icon-sm" title={t("Info")} onClick={() => setInfo(f)}><Info /></Button>
            <Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => setEditFile(f)}><Pencil /></Button>
            <FileActions file={f} viewPath={`/api/v4/ui/docstorec/${custId}/file/view/${f.id}`} downloadPath={`/api/v4/ui/docstorec/${custId}/file/download/${f.id}`} />
            <Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => deleteFile(f)}><Trash2 /></Button>
          </>} />
      )}
      {tab === "ppp" && <PatchPanelFiles custId={custId} history={false} />}
      {tab === "ppph" && <PatchPanelFiles custId={custId} history />}
      <Dialog open={!!dirDialog} onOpenChange={(o) => !o && setDirDialog(null)}>
        <DialogContent>
          <DialogHeader><DialogTitle>{dirDialog?.mode === "edit" ? t("Edit folder") : t("New folder")}</DialogTitle></DialogHeader>
          {dirDialog && <DirForm key={dirDialog.dir?.id ?? "new"} reservedPrefix initial={dirDialog.dir ?? { parent_dir_id: dirId || undefined }} parents={dirOptions}
            action={(body) => dirDialog.mode === "edit" ? api(`/admin/api/v4/docstorec/dir/${dirDialog.dir!.id}`, { method: "PUT", body: { ...body, cust_id: custId } }) : post(`/admin/api/v4/docstorec/${custId}/dir`, body)}
            onDone={() => setDirDialog(null)} />}
        </DialogContent>
      </Dialog>
      <Dialog open={upload || !!editFile} onOpenChange={(o) => !o && (setUpload(false), setEditFile(null))}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader><DialogTitle>{editFile ? `Edit ${editFile.name}` : t("Upload file")}</DialogTitle></DialogHeader>
          <FileUploadForm dirs={dirOptions.map((d) => ({ ...d, customer: true }))} defaultDir={dirId || undefined} editing={editFile ?? undefined} onUploaded={() => (setUpload(false), setEditFile(null))}
            action={(fd) => editFile ? api(`/admin/api/v4/docstorec/file/${editFile.id}`, { method: "PUT", body: fd }) : api(`/admin/api/v4/docstorec/${custId}/file`, { method: "POST", body: fd })} />
        </DialogContent>
      </Dialog>
      <Dialog open={!!info} onOpenChange={(o) => !o && setInfo(null)}>
        <DialogContent className="sm:max-w-lg"><DialogHeader><DialogTitle>{t("File information")}</DialogTitle></DialogHeader>{info && <FileInfo path={`/admin/api/v4/docstorec/file/info/${info.id}`} />}</DialogContent>
      </Dialog>
    </>
  );
}
