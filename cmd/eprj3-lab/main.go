// Command eprj3-lab applies reviewed changes to a live .eprj3 project.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/zhoushoujianwork/eprj3-lab/internal/apply"
	"github.com/zhoushoujianwork/eprj3-lab/internal/client"
)

const macExe = "/Applications/嘉立创EDA(专业版).app/Contents/MacOS/LCEDA-Pro"

const usage = `用法：
  eprj3-lab apply --project <工程.eprj3> --change <改动.json|->

改动文件示例：
  {"file":"sch/Schematic1/P1.esch2","ops":[
    {"op":"set","type":"ATTR","id":"9103333c53ab0efa","expect":{"value":"R1"},"set":{"value":"R9"}}]}

结果以 JSON 输出，status 为 applied、rejected、rolled_back 或 unknown；只有 applied 时退出码为 0。
`

func main() {
	if len(os.Args) < 2 || os.Args[1] != "apply" {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := runApply(os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(1)
	}
}

func runApply(args []string) error {
	fs := flag.NewFlagSet("apply", flag.ExitOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage); fs.PrintDefaults() }
	project := fs.String("project", "", "工程索引文件（.eprj3）")
	changeFile := fs.String("change", "", "改动文件，- 表示标准输入")
	exe := fs.String("lceda", envOr("LCEDA_PRO", macExe), "官方客户端可执行文件，也可用环境变量 LCEDA_PRO 指定")
	timeout := fs.Duration("sync-timeout", 30*time.Second, "等待编辑器同步的时间")
	fs.Parse(args)
	if filepath.Ext(*project) != ".eprj3" || *changeFile == "" {
		fs.Usage()
		os.Exit(2)
	}
	ch, err := readChange(*changeFile)
	if err != nil {
		return err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	c, err := client.Start(*exe)
	if err != nil {
		return err
	}
	defer c.Close()
	s, err := c.Open(*project)
	if err != nil {
		return err
	}
	a := apply.Applier{Editor: s, Validator: c, SnapshotDir: filepath.Join(cache, "eprj3-lab", "snapshots"), SyncTimeout: *timeout, Poll: 200 * time.Millisecond}
	res := a.Run(filepath.Dir(*project), ch)
	if err := s.Close(); err != nil {
		fmt.Fprintln(os.Stderr, "警告：关闭编辑器会话失败：", err)
	}
	out, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if res.Status != apply.Applied {
		return fmt.Errorf("改动没有生效")
	}
	return nil
}

func readChange(name string) (ch apply.Change, err error) {
	in := io.Reader(os.Stdin)
	if name != "-" {
		f, err := os.Open(name)
		if err != nil {
			return ch, err
		}
		defer f.Close()
		in = f
	}
	dec := json.NewDecoder(in)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ch); err != nil {
		return ch, fmt.Errorf("改动文件无法解析：%w", err)
	}
	return ch, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
