package core

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// 软件内安装只支持 Windows 绿色版:下载的 zip 解压后直接替换 CommBox.exe 所在目录里的文件。
// macOS 仍是下载 DMG 后由用户拖进"应用程序",Linux 只发命令行版。
const (
	updateMainExe   = "CommBox.exe"
	updateOldSuffix = ".old"                    // 被替换下来的旧文件,下次启动时删除
	updateOldList   = ".commbox-update-old"     // 记下换下来的旧文件,只删这些,不碰目录里别的 *.old
	updateStageDir  = ".commbox-update-staged"  // 解压新文件的临时目录,与程序同盘,改名才不会跨盘
	updateCacheName = "CommBox-update-download" // 软件内安装时安装包的下载目录名
)

// ErrUpdateUnsupported 表示当前平台或运行方式不能软件内安装,只能下载后手动安装。
var ErrUpdateUnsupported = errors.New("当前平台或运行方式不支持软件内安装")

// updateInstallDir 返回要替换的程序目录。只认 Windows 上名为 CommBox.exe 的程序,
// go run 出来的临时 exe、改过名的 exe 都不自动替换。
func updateInstallDir() (string, bool) {
	if runtime.GOOS != "windows" {
		return "", false
	}
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	if !strings.EqualFold(filepath.Base(exe), updateMainExe) {
		return "", false
	}
	return filepath.Dir(exe), true
}

// CanInstallUpdate 判断这次发布能否在软件内直接安装。
func CanInstallUpdate(info UpdateInfo) bool {
	_, ok := updateInstallDir()
	return ok && info.AssetURL != "" && strings.HasSuffix(info.AssetName, ".zip") && validSHA256(info.SHA256)
}

// UpdateCacheDir 是软件内安装时下载安装包的目录,装好后安装包即删除。
func UpdateCacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "CommBox", updateCacheName)
}

// InstallUpdate 用下载好的 zip 替换正在运行的程序,返回重启时要运行的 exe。
// 安装包已在下载时按发布说明的 SHA256 校验过。
func InstallUpdate(pkg string) (string, error) {
	dir, ok := updateInstallDir()
	if !ok {
		return "", ErrUpdateUnsupported
	}
	return installZip(pkg, dir)
}

const (
	maxUpdateArchiveFiles        = 4096
	maxUpdateArchiveUncompressed = uint64(512 << 20)
)

// validateUpdateArchive 在创建临时目录或写入任何文件前,检查 ZIP 中所有待解压文件。
// 返回与 ZIP 条目一一对应的规范化相对路径;目录项对应空字符串。
func validateUpdateArchive(entries []*zip.File) ([]string, error) {
	if len(entries) > maxUpdateArchiveFiles {
		return nil, errors.New("安装包文件数量超出限制")
	}
	rels := make([]string, len(entries))
	seen := make(map[string]struct{}, len(entries))
	var total uint64
	for i, f := range entries {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		clean := path.Clean(strings.ReplaceAll(f.Name, `\`, "/"))
		if path.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, ":") {
			return nil, fmt.Errorf("安装包里的路径不安全: %s", f.Name)
		}
		if !f.Mode().IsRegular() || f.UncompressedSize64 > maxUpdateArchiveUncompressed-total {
			return nil, errors.New("安装包文件类型或解压大小不安全")
		}
		total += f.UncompressedSize64
		key := strings.ToLower(clean)
		if _, ok := seen[key]; ok {
			return nil, errors.New("安装包包含重复文件")
		}
		seen[key] = struct{}{}
		rel := filepath.FromSlash(clean)
		if !filepath.IsLocal(rel) { return nil,errors.New("安装包路径不是本地相对路径") }
		for _, part := range strings.Split(clean,"/") {
			lower:=strings.ToLower(part)
			if strings.HasPrefix(lower,".commbox-update-") || strings.HasSuffix(lower,updateOldSuffix) || strings.HasSuffix(part,".") || strings.HasSuffix(part," ") || strings.ContainsRune(part,0) {
				return nil,fmt.Errorf("安装包包含保留路径: %s",f.Name)
			}
		}
		rels[i] = rel
	}
	return rels, nil
}

// installZip 把 zip 里的文件装进 dir。Windows 不能覆盖正在运行的 exe,但可以改名:
// 旧文件改名为 *.old,新文件放到原位置,任何一步失败都把已改名的文件改回来。
// 用户数据在 %APPDATA%\CommBox,不在程序目录,不受影响。
// A directory reservation is atomic across processes. After a crash it is
// intentionally left in place; an operator must verify recovery before removal.
const updateLockName = ".commbox-update-lock"

func acquireUpdateInstallLock(dir string) (func(), error) {
	lock := filepath.Join(dir, updateLockName)
	if err := os.Mkdir(lock, 0700); err != nil {
		return nil, fmt.Errorf("更新目录被占用或存在待恢复锁 %s: %w", lock, err)
	}
	return func(){ _ = os.Remove(lock) }, nil
}

func installZip(pkg, dir string) (string, error) {
	release, err := acquireUpdateInstallLock(dir)
	if err != nil { return "", err }
	needsRecovery := false
	defer func(){if !needsRecovery {release()}}()
	z, err := zip.OpenReader(pkg)
	if err != nil {
		return "", fmt.Errorf("安装包不是有效的 zip: %w", err)
	}
	defer z.Close()

	rels, err := validateUpdateArchive(z.File)
	if err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(dir, updateStageDir+"-")
	if err != nil {
		return "", fmt.Errorf("程序目录不能写入(%w),请下载安装包后手动解压覆盖", err)
	}
	defer func(){if !needsRecovery {_ = os.RemoveAll(stage)}}()

	var files []string // 相对 dir 的路径
	hasMain := false
	for i, f := range z.File {
		rel := rels[i]
		if rel == "" { // 目录项不需要解压,父目录由文件项创建
			continue
		}
		dst := filepath.Join(stage, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		if err := extractZipFile(f, dst); err != nil {
			return "", fmt.Errorf("解压 %s 失败: %w", f.Name, err)
		}
		files = append(files, rel)
		hasMain = hasMain || strings.EqualFold(rel, updateMainExe)
	}
	if !hasMain {
		return "", fmt.Errorf("安装包里没有 %s", updateMainExe)
	}

	var done []updateMoved
	rollback := func(cause error) error {
		recoveryErr:=rollbackUpdateFiles(done,os.Remove,os.Rename)
		if recoveryErr!=nil {
			needsRecovery=true
			return errors.Join(cause,recoveryErr,fmt.Errorf("更新回滚未完成，保留锁和暂存目录: %s",stage))
		}
		return cause
	}
	for _, rel := range files {
		target := filepath.Join(dir,rel)
		for p := filepath.Dir(rel); p != "."; p = filepath.Dir(p) {
			info, err := os.Lstat(filepath.Join(dir,p))
			if os.IsNotExist(err) { continue }
			if err != nil { return "", rollback(err) }
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { return "", rollback(fmt.Errorf("不安全的安装目录: %s",p)) }
		}
		if err := os.MkdirAll(filepath.Dir(target),0o755); err != nil { return "", rollback(err) }
		m := updateMoved{target:target}
		// Even if the live target is absent, an existing backup is evidence
		// of an interrupted install. Do not conceal it with a new version.
		if _, err := os.Lstat(target+updateOldSuffix); err == nil {
			return "",rollback(fmt.Errorf("存在待恢复备份: %s",target+updateOldSuffix))
		} else if !os.IsNotExist(err) { return "",rollback(err) }
		if info, err := os.Lstat(target); err == nil {
			if !info.Mode().IsRegular() { return "", rollback(fmt.Errorf("安装目标不是普通文件: %s",rel)) }
			m.old = target+updateOldSuffix
			if err := os.Rename(target,m.old); err != nil { return "", rollback(err) }
		} else if !os.IsNotExist(err) { return "", rollback(err) }
		done = append(done,m)
		if err := os.Rename(filepath.Join(stage,rel),target); err != nil { return "", rollback(err) }
	}
	var old []string
	for _, m := range done {
		if m.old != "" {
			old = append(old, m.old)
		}
	}
	addOldFiles(dir, old) // 记不下来只是旧文件留着,新版本已经装好
	return filepath.Join(dir, updateMainExe), nil
}

// addOldFiles 把换下来的旧文件追加进清单。连续更新两次而中间没重启时,上一次的也还在里面。
func addOldFiles(dir string, old []string) {
	list := filepath.Join(dir, updateOldList)
	seen := map[string]bool{}
	var names []string
	for _, name := range append(readOldFiles(list), old...) {
		// The cleanup list only owns root-level files. Never reduce a nested
		// backup to its basename: that could delete an unrelated root file.
		if filepath.IsAbs(name) {
			rel,err:=filepath.Rel(dir,name)
			if err!=nil || filepath.Dir(rel)!="." {continue}
			name=rel
		}
		if filepath.Base(name)!=name || strings.ContainsAny(name,"/\\:") || !strings.HasSuffix(name,updateOldSuffix){continue}
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	os.WriteFile(list, []byte(strings.Join(names, "\n")+"\n"), 0o644)
}

func readOldFiles(list string) []string {
	data, err := os.ReadFile(list)
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(string(data), "\n") {
		// 只认本目录的 *.old 文件名:清单被改坏时也不会删到别的文件或别的目录
		if name := strings.TrimSpace(line); name != "" && !strings.ContainsAny(name, `\/:`) && strings.HasSuffix(name, updateOldSuffix) {
			names = append(names, name)
		}
	}
	return names
}

func extractZipFile(f *zip.File, dst string) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(w, io.LimitReader(r, int64(f.UncompressedSize64)+1))
	if err != nil || uint64(n) != f.UncompressedSize64 {
		w.Close()
		return errors.New("安装包解压长度不一致")
	}
	return w.Close()
}

// CleanupUpdate 删除上次更新换下来的旧文件和残留的解压目录、下载目录。
// 启动时调用,失败不影响运行:刚重启时旧进程可能还没退出,删不掉的下次再删。
func CleanupUpdate() {
	dir, ok := updateInstallDir()
	if !ok {
		return
	}
	cleanupUpdateDir(dir)
	// Downloads can belong to a different running instance; never purge them here.
}

func cleanupUpdateDir(dir string) {
	release, err := acquireUpdateInstallLock(dir)
	if err != nil { return }
	defer release()
	// Do not delete a crashed install's stage; retain it for manual recovery.
	list := filepath.Join(dir, updateOldList)
	var left []string
	for _, name := range readOldFiles(list) {
		backup := filepath.Join(dir,name)
		info, err := os.Lstat(backup)
		if os.IsNotExist(err) { continue }
		if err != nil || !info.Mode().IsRegular() { left = append(left,name);continue }
		target, err := os.Lstat(strings.TrimSuffix(backup,updateOldSuffix))
		if err != nil || !target.Mode().IsRegular() { left=append(left,name);continue }
		if err := os.Remove(backup); err != nil && !errors.Is(err, os.ErrNotExist) { left = append(left,name) }
	}
	if len(left) == 0 {
		os.Remove(list)
		return
	}
	os.WriteFile(list, []byte(strings.Join(left, "\n")+"\n"), 0o644)
}

// StartInstalledUpdate 启动新安装的程序,调用方随后退出当前进程。
func StartInstalledUpdate(exe string) error {
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	return cmd.Start()
}

type updateMoved struct{target,old string}

// rollbackUpdateFiles returns only rollback failures. The caller retains the
// install reservation and staging evidence whenever recovery is incomplete.
func rollbackUpdateFiles(done []updateMoved,remove func(string)error,rename func(string,string)error) error {
	var failure error
	for i:=len(done)-1;i>=0;i--{
		m:=done[i]
		if err:=remove(m.target);err!=nil&&!os.IsNotExist(err){
			failure=errors.Join(failure,fmt.Errorf("回滚删除 %s: %w",m.target,err))
			continue
		}
		if m.old!=""{
			if err:=rename(m.old,m.target);err!=nil{failure=errors.Join(failure,fmt.Errorf("回滚恢复 %s（保留备份 %s）: %w",m.target,m.old,err))}
		}
	}
	return failure
}
