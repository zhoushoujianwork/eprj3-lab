# eprj3-lab

让 AI 安全地修改嘉立创EDA `.eprj3` 工程：AI 只提出改动，程序负责快照、校验、写入、与编辑器核对，不一致就回滚。

参赛话题：#嘉立创EDA AI生态热身赛

> 状态：早期开发。能把设计文件自动做成通过 DRC 的工程；设计文件目前由 AI 编程助手编写，还没有内置 Agent。

## 要解决的问题

`.eprj3` 是纯文本工程，AI 可以直接改文件，但直接改有实际风险。2026-12-23 在官方客户端 4.1.123 上实测：

- 编辑器里有未保存的修改时改磁盘文件，未保存的修改会直接丢失，命令返回里没有冲突提示。
- 写入损坏的文件后，编辑器仍显示旧内容，磁盘和画面从此不一致。
- 官方 CLI 返回 `ok:true` 只表示代码跑完，不表示改动正确。

给谁用：想让 AI 帮忙改原理图和 PCB，又不想丢失手工修改的嘉立创EDA用户。

## 目标验收表

| # | 目标 | 通过标准 | 状态 |
|---|---|---|---|
| 1 | 安全改写 `.eprj3` | 冲突、坏数据、同步失败都不损坏工程，可回滚 | 进行中：冲突和坏数据已现场验证，回滚仅单元测试 |
| 2 | 双灯闪烁板 | DRC 0、全部连通、无人工介入 | 进行中：从设计文件到成板已通过；从一句需求到设计文件还没有做成产品流程 |
| 3 | USB 转串口板 | 同上 | 未开始 |
| 4 | PD 快充取电板 | 同上 | 未开始 |
| 5 | 锂电池充电升压板 | 同上 | 未开始 |
| 6 | 桌面应用 | 对话、预览、改动记录，配合官方客户端使用 | 未开始 |
| 7 | 多模型验证 | 同一版本、同一组例子，至少一家厂商通过 | 未开始 |

## 试用

需要 Go 1.26+ 和嘉立创EDA专业版客户端（在 macOS、4.1.123、半离线模式下测试过，其他环境未测）。请先用测试工程。

```bash
go build -o bin/eprj3-lab ./cmd/eprj3-lab
```

```bash
bin/eprj3-lab apply --project <工程目录>/<工程名>.eprj3 --change change.json
```

`change.json` 示例，把位号 R1 改成 R9，`expect` 写明改动所依据的内容，对不上就拒绝：

```json
{"file": "sch/Schematic1/P1.esch2", "ops": [
  {"op": "set", "type": "ATTR", "id": "<记录 id>", "expect": {"value": "R1"}, "set": {"value": "R9"}}
]}
```

写入期间请不要在编辑器里操作同一工程：保存之后到写入之前的新修改仍可能被覆盖。快照保存在系统缓存目录的 `eprj3-lab/snapshots`。

### 从设计文件生成整块板

设计文件写明器件（立创料号）、网络和摆放位置，程序负责建工程、画原理图、导入 PCB、布线、铺地和 DRC：

```bash
bin/eprj3-lab build --design examples/blinker/design.json --name blinker-demo
```

预期结果：官方客户端工程目录里出现 `blinker-demo`，输出 `"drc": "passed"`、`"violations": []`，退出码 0。已有同名工程时会报错，不会覆盖。

| 原理图 | PCB |
|---|---|
| ![原理图](examples/blinker/schematic.png) | ![PCB](examples/blinker/pcb.png) |

任何一步对不上都会停下并说明原因：料号与预期的值不符、引脚漏接或多接、器件没有到位、DRC 有问题或没有检查完整。

设计说明见 [docs/design.md](docs/design.md)，开发过程见 [docs/devlog.md](docs/devlog.md)。

## 与作者已有项目的关系

作者在赛前已有两个项目：开源的 [easyeda-agent](https://github.com/zhoushoujianwork/easyeda-agent) 和未开源的 EdaDesk，两者都通过网页版编辑器的扩展接口工作。
本项目在赛事期间新建，面向官方桌面客户端的 `.eprj3` 文件和官方 CLI，代码从头编写，不搬用上述两个项目的代码；四个验收例子的板子需求与 EdaDesk 首页示例相同，用来对比效果。

## 许可证

[MIT](LICENSE)
