# 结构查询路由

查调用方、影响面、接口实现时，先按下面的顺序使用结构工具；两者都查不到再用文本搜索。

1. 默认用 graphify：`graphify affected <symbol> --relation calls`、`graphify related <symbol>` 等结构查询。
2. 只有 graphify 返回空结果，或报 `No unique node match` 找不到唯一节点时，才用 CodeGraph 核实（如 `codegraph callers`、`codegraph callees`）。回答里标明结论来自哪个工具。
3. CodeGraph 仍为空时，再用 `grep`、`rg` 等文本搜索补充。
4. 回答不写“没有调用方”，只说明查过哪些工具、为什么没有结果。

已知缺口：graphify 返回非空但不全（少列调用方）时不会触发 CodeGraph 核实，这条规则兜不住；需要完整影响面时，可主动用 CodeGraph 交叉核对。