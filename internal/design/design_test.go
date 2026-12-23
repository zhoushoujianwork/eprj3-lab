package design

import (
	"strings"
	"testing"
)

const good = `{"name":"a","title":"t","board":{"widthMm":10,"heightMm":10},
"parts":[{"ref":"R1","lcsc":"C1","value":"1k","sch":[0,0,0],"pcb":[5,5,0]},{"ref":"R2","lcsc":"C1","value":"1k","sch":[0,0,0],"pcb":[5,5,0]}],
"nets":{"A":["R1.1","R2.1"],"B":["R1.2","R2.2"]},"power":{"A":"Power"}}`

func TestRead(t *testing.T) {
	if _, err := Read(strings.NewReader(good)); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string][2]string{
		"位号重复":   {`"ref":"R2"`, `"ref":"R1"`},
		"器件在板外":  {`[5,5,0]}]`, `[50,5,0]}]`},
		"引脚用了两次": {`"R2.2"`, `"R2.1"`},
		"器件不存在":  {`"R2.2"`, `"R9.2"`},
		"单脚网络":   {`,"R2.2"`, ``},
		"字段拼错":   {`"title"`, `"titel"`},
		"电源无效":   {`"Power"`, `"Powr"`},
		"工程名带路径": {`"name":"a"`, `"name":"../a"`},
	} {
		if _, err := Read(strings.NewReader(strings.Replace(good, r[0], r[1], 1))); err == nil {
			t.Errorf("%s 没有被发现", name)
		}
	}
}
