// Package workspace reads the selected worktree. The controller supplies no
// paths to git; review commands resolve only against this bounded manifest.
package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"myagents/internal/protocol"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

type Repo struct{ Root string }
type limitBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitBuffer) Write(p []byte) (int, error) {
	if len(p) > b.max-b.Len() {
		return 0, errors.New("Git 输出超过预览上限")
	}
	return b.Buffer.Write(p)
}
func (r Repo) git(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	bin := "git"
	if _, err := os.Stat("/usr/bin/git"); err == nil {
		bin = "/usr/bin/git"
	}
	cmd := exec.CommandContext(ctx, bin, append([]string{"--no-optional-locks", "--literal-pathspecs", "-c", "core.fsmonitor=false", "-c", "color.ui=false"}, args...)...)
	cmd.Dir = r.Root
	cmd.Env = []string{"PATH=/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin", "LANG=C", "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	out := &limitBuffer{max: 2 << 20}
	cmd.Stdout = out
	err := cmd.Run()
	return out.String(), err
}
func OpenRepo(ctx context.Context, path string) (Repo, error) {
	if !filepath.IsAbs(path) {
		return Repo{}, errors.New("请选择 Git 仓库的绝对路径")
	}
	dir, e := filepath.EvalSymlinks(path)
	if e != nil {
		return Repo{}, e
	}
	r := Repo{Root: dir}
	got, e := r.git(ctx, "rev-parse", "--show-toplevel")
	if e != nil {
		return Repo{}, errors.New("无法打开 Git 工作区，请确认 Git 已安装且目录受信任")
	}
	base, e := filepath.EvalSymlinks(strings.TrimSuffix(got, "\n"))
	if e != nil || base != dir {
		return Repo{}, errors.New("请选择 Git 仓库的根目录，避免将父目录意外共享")
	}
	return r, nil
}
func hidden(path string) bool {
	name := strings.ToLower(filepath.Base(path))
	return strings.HasPrefix(name, ".env") || strings.HasSuffix(name, ".pem") || strings.HasSuffix(name, ".key") || name == "id_rsa" || name == "id_ed25519" || name == ".npmrc" || name == "credentials.json" || name == "auth.json"
}
func (r Repo) Snapshot(parent context.Context) (branch string, files []protocol.File, warning string, err error) {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	branch, e := r.git(ctx, "symbolic-ref", "--short", "-q", "HEAD")
	if e != nil {
		branch, _ = r.git(ctx, "rev-parse", "--short", "HEAD")
	}
	branch = strings.TrimSpace(branch)
	status, e := r.git(ctx, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all")
	if e != nil {
		return "", nil, "", errors.New("Git 状态读取失败或文件过多")
	}
	head, headErr := r.git(ctx, "rev-parse", "--verify", "HEAD")
	head = strings.TrimSpace(head)
	root, e := os.OpenRoot(r.Root)
	if e != nil {
		return "", nil, "", e
	}
	defer root.Close()
	bytesLeft := 768 << 10
	for _, entry := range strings.Split(status, "\x00") {
		if len(entry) < 4 {
			continue
		}
		path := entry[3:]
		if len(files) >= 64 || bytesLeft <= 0 {
			warning = "仅预览前 64 个文件或 768 KiB 差异"
			break
		}
		if !filepath.IsLocal(path) || !utf8.ValidString(path) || hidden(path) {
			warning = "部分路径或敏感文件已隐藏"
			continue
		}
		file := protocol.File{Path: path}
		info, statErr := root.Lstat(path)
		switch {
		case statErr == nil && (!info.Mode().IsRegular() || info.Size() > 192<<10):
			file.Warning = "特殊文件或文件超过 192 KiB，请在电脑查看"
		case headErr != nil || entry[:2] == "??":
			data, e := root.ReadFile(path)
			if e != nil || len(data) > 192<<10 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
				file.Warning = "二进制或不可读取的文件"
				break
			}
			src := strings.TrimSuffix(string(data), "\n")
			if len(data) == 0 {
				file.Warning = "空文件"
				break
			}
			file.Diff = fmt.Sprintf("@@ -0,0 +1,%d @@\n+", strings.Count(src, "\n")+1) + strings.ReplaceAll(src, "\n", "\n+") + "\n"
			if data[len(data)-1] != '\n' {
				file.Diff += "\\ No newline at end of file\n"
			}
		default:
			patch, e := r.git(ctx, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-color", "--unified=3", head, "--", path)
			if e != nil || len(patch) > 192<<10 || !utf8.ValidString(patch) {
				file.Warning = "差异过大或无法读取"
				break
			}
			if !strings.Contains(patch, "\n@@ ") {
				file.Warning = "二进制、仅元数据变化或无净文本差异"
				break
			}
			file.Diff = patch
		}
		if len(file.Diff) > bytesLeft {
			warning = "预览总量超过 768 KiB"
			break
		}
		bytesLeft -= len(file.Diff)
		if strings.Count(file.Diff, "\n") > 1800 {
			file.Warning = "差异超过 1800 行，请在电脑查看"
			file.Diff = ""
		}
		for _, row := range protocol.Rows(file.Diff) {
			if row.Sign == "+" {
				file.Added++
			}
			if row.Sign == "-" {
				file.Removed++
			}
		}
		file.Revision = fmt.Sprintf("%x", sha256.Sum256([]byte(head+"\x00"+path+"\x00"+file.Diff)))
		files = append(files, file)
	}
	if ctx.Err() != nil {
		return "", nil, "", ctx.Err()
	}
	return branch, files, warning, nil
}
