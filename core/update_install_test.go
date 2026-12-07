package core

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// writeZip 按给定的文件名和内容写一个 zip,模拟发布的 Windows 绿色版包(平铺,没有顶层目录)。
func writeZip(t *testing.T, files [][2]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "CommBox-9.9.9-Windows-x64.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for _, file := range files {
		e, err := w.Create(file[0])
		if err != nil {
			t.Fatal(err)
		}
		e.Write([]byte(file[1]))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return path
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestValidateUpdateArchiveRejectsUnsafeMetadata(t *testing.T) {
	regular := func(name string, size uint64) *zip.File {
		h := zip.FileHeader{Name: name, UncompressedSize64: size}
		h.SetMode(0o644)
		return &zip.File{FileHeader: h}
	}
	symlinkHeader := zip.FileHeader{Name: "link"}
	symlinkHeader.SetMode(os.ModeSymlink | 0o777)
	tooMany := make([]*zip.File, maxUpdateArchiveFiles+1)
	for i := range tooMany {
		tooMany[i] = regular("entry-"+strconv.Itoa(i), 1)
	}
	cases := []struct {
		name    string
		entries []*zip.File
	}{
		{name: "too many entries", entries: tooMany},
		{name: "single oversized entry", entries: []*zip.File{regular("large.bin", maxUpdateArchiveUncompressed+1)}},
		{name: "aggregate oversized entries", entries: []*zip.File{regular("a.bin", maxUpdateArchiveUncompressed), regular("b.bin", 1)}},
		{name: "symbolic link", entries: []*zip.File{{FileHeader: symlinkHeader}}},
		{name: "duplicate normalized path", entries: []*zip.File{regular("bin/../CommBox.exe", 1), regular("CommBox.exe", 1)}},
		{name: "case-insensitive duplicate", entries: []*zip.File{regular("README.txt", 1), regular("readme.TXT", 1)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := validateUpdateArchive(tc.entries); err == nil {
				t.Fatal("应拒绝不安全的 ZIP 元数据")
			}
		})
	}
}

func TestInstallZipReplacesFiles(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"CommBox.exe": "old exe", "README-Windows.txt": "old readme", "keep.old": "用户自己的文件", "notes.txt": "用户的笔记"})
	pkg := writeZip(t, [][2]string{{"CommBox.exe", "new exe"}, {"README-Windows.txt", "new readme"}, {"CommBox使用手册.md", "manual"}})

	exe, err := installZip(pkg, dir)
	if err != nil {
		t.Fatal(err)
	}
	if exe != filepath.Join(dir, "CommBox.exe") {
		t.Fatalf("重启路径错误: %q", exe)
	}
	for name, want := range map[string]string{"CommBox.exe": "new exe", "README-Windows.txt": "new readme", "CommBox使用手册.md": "manual", "CommBox.exe.old": "old exe", "notes.txt": "用户的笔记"} {
		if got := readFile(t, filepath.Join(dir, name)); got != want {
			t.Fatalf("%s = %q, 应为 %q", name, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, updateStageDir)); !os.IsNotExist(err) {
		t.Fatal("解压目录应已删除")
	}

	cleanupUpdateDir(dir)
	for _, name := range []string{"CommBox.exe.old", "README-Windows.txt.old", updateOldList} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("清理后 %s 应已删除", name)
		}
	}
	// 不是这次换下来的 *.old 不能删:程序可能放在"下载"这类杂乱的目录里
	if got := readFile(t, filepath.Join(dir, "keep.old")); got != "用户自己的文件" {
		t.Fatal("不应删除用户自己的 .old 文件")
	}
}

// 删不掉的旧文件(旧进程还没退出)留在清单里,下次再删;已删掉的从清单里去掉。
func TestCleanupKeepsUndeletedOldFiles(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.exe.old": "1", "a.exe": "new"})
	if err := os.Mkdir(filepath.Join(dir, "busy.exe.old"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 非空目录 os.Remove 删不掉,用来模拟正在运行、删不掉的旧 exe
	writeFiles(t, filepath.Join(dir, "busy.exe.old"), map[string]string{"x": "x"})
	addOldFiles(dir, []string{filepath.Join(dir, "a.exe.old"), filepath.Join(dir, "busy.exe.old"), "missing.exe.old"})

	cleanupUpdateDir(dir)
	if _, err := os.Stat(filepath.Join(dir, "a.exe.old")); !os.IsNotExist(err) {
		t.Fatal("能删的旧文件应已删除")
	}
	if got := readOldFiles(filepath.Join(dir, updateOldList)); len(got) != 1 || got[0] != "busy.exe.old" {
		t.Fatalf("清单里应只剩删不掉的文件: %q", got)
	}
}

// 清单被改坏时只认本目录的 *.old 文件名,不会删到别处。
func TestReadOldFilesIgnoresUnsafeNames(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, updateOldList)
	os.WriteFile(list, []byte("ok.exe.old\n../evil.old\nC:\\Windows\\x.old\nnotes.txt\n\n"), 0o644)
	if got := readOldFiles(list); len(got) != 1 || got[0] != "ok.exe.old" {
		t.Fatalf("只应认出 ok.exe.old: %q", got)
	}
}

// 中途失败时把已替换的文件全部换回去,程序目录保持原样。
func TestInstallZipRollsBack(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"CommBox.exe": "old exe"})
	if err:=os.Mkdir(filepath.Join(dir,"README-Windows.txt"),0700);err!=nil{t.Fatal(err)}
	pkg := writeZip(t, [][2]string{{"CommBox.exe", "new exe"}, {"README-Windows.txt", "x"}})

	if _, err := installZip(pkg, dir); err == nil {
		t.Fatal("目标路径被文件挡住时应报错")
	}
	if got := readFile(t, filepath.Join(dir, "CommBox.exe")); got != "old exe" {
		t.Fatalf("失败后应恢复旧 exe, 实际 %q", got)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), updateOldSuffix) || e.Name() == updateStageDir || e.Name() == updateOldList {
			t.Fatalf("失败后不应留下 %s", e.Name())
		}
	}
}

func TestInstallZipRejectsBadPackages(t *testing.T) {
	for name, files := range map[string][][2]string{
		"缺主程序":  {{"README-Windows.txt", "x"}},
		"路径穿越":  {{"CommBox.exe", "x"}, {"../evil.exe", "x"}},
		"绝对路径":  {{"CommBox.exe", "x"}, {"/evil.exe", "x"}},
		"盘符路径":  {{"CommBox.exe", "x"}, {"C:/evil.exe", "x"}},
		"反斜杠穿越": {{"CommBox.exe", "x"}, {`..\evil.exe`, "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"CommBox.exe": "old exe"})
			if _, err := installZip(writeZip(t, files), dir); err == nil {
				t.Fatal("应拒绝这个安装包")
			}
			if got := readFile(t, filepath.Join(dir, "CommBox.exe")); got != "old exe" {
				t.Fatalf("拒绝后程序不应被改动: %q", got)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil.exe")); !os.IsNotExist(err) {
				t.Fatal("不应写到程序目录外")
			}
		})
	}
	if _, err := installZip(filepath.Join(t.TempDir(), "missing.zip"), t.TempDir()); err == nil {
		t.Fatal("不是 zip 时应报错")
	}
}

// 测试程序不叫 CommBox.exe,不能软件内安装,只提供下载。
func TestCanInstallUpdateNeedsCommBoxExe(t *testing.T) {
	info := UpdateInfo{AssetURL: "https://gitee.com/a.zip", AssetName: "CommBox-9.9.9-Windows-x64.zip"}
	if CanInstallUpdate(info) {
		t.Fatal("测试程序不是 CommBox.exe,不应允许软件内安装")
	}
	if _, err := InstallUpdate("x.zip"); err != ErrUpdateUnsupported {
		t.Fatalf("应返回 ErrUpdateUnsupported, 得到 %v", err)
	}
}

func TestAuditInstallLockAndRecoveryBackup(t *testing.T) {
	dir:=t.TempDir()
	writeFiles(t,dir,map[string]string{"CommBox.exe":"old","missing.exe.old":"recovery"})
	pkg:=writeZip(t,[][2]string{{"CommBox.exe","new"}})
	release,err:=acquireUpdateInstallLock(dir);if err!=nil{t.Fatal(err)}
	if _,err:=installZip(pkg,dir);err==nil{t.Fatal("concurrent install accepted")}
	addOldFiles(dir,[]string{"missing.exe.old"})
	cleanupUpdateDir(dir)
	release()
	cleanupUpdateDir(dir)
	if got:=readFile(t,filepath.Join(dir,"missing.exe.old"));got!="recovery"{t.Fatal("recovery backup lost")}
	writeFiles(t,dir,map[string]string{"CommBox.exe.old":"earlier"})
	if _,err:=installZip(pkg,dir);err==nil{t.Fatal("existing backup overwritten")}
	if got:=readFile(t,filepath.Join(dir,"CommBox.exe.old"));got!="earlier"{t.Fatal("backup changed")}
	if got:=readFile(t,filepath.Join(dir,"CommBox.exe"));got!="old"{t.Fatal("program changed")}
}

func TestAuditRejectReservedPathsAndMissingTargetRecovery(t *testing.T) {
	for _,name:=range []string{updateLockName+"/x",updateOldList,"CommBox.exe.old","file.","file "} {
		dir:=t.TempDir()
		writeFiles(t,dir,map[string]string{"CommBox.exe":"original"})
		pkg:=writeZip(t,[][2]string{{"CommBox.exe","new"},{name,"unsafe"}})
		if _,err:=installZip(pkg,dir);err==nil{t.Fatalf("accepted reserved path %q",name)}
		if got:=readFile(t,filepath.Join(dir,"CommBox.exe"));got!="original"{t.Fatal("program changed")}
	}
	dir:=t.TempDir()
	writeFiles(t,dir,map[string]string{"CommBox.exe.old":"recover me"})
	pkg:=writeZip(t,[][2]string{{"CommBox.exe","new"}})
	if _,err:=installZip(pkg,dir);err==nil{t.Fatal("interrupted installation was concealed")}
	if got:=readFile(t,filepath.Join(dir,"CommBox.exe.old"));got!="recover me"{t.Fatal("backup changed")}
	if _,err:=os.Stat(filepath.Join(dir,"CommBox.exe"));!os.IsNotExist(err){t.Fatal("unexpected program replacement")}
}

func TestAuditPackageAllowlistProtectsWorkspace(t *testing.T){
	dir:=t.TempDir()
	writeFiles(t,dir,map[string]string{"CommBox.exe":"current","workspace.json":"user data"})
	pkg:=writeZip(t,[][2]string{{"CommBox.exe","new"},{"workspace.json","overwrite"}})
	if _,err:=installZip(pkg,dir);err==nil{t.Fatal("unexpected package file accepted")}
	if got:=readFile(t,filepath.Join(dir,"workspace.json"));got!="user data"{t.Fatal("workspace changed")}
	if got:=readFile(t,filepath.Join(dir,"CommBox.exe"));got!="current"{t.Fatal("program changed")}
}
