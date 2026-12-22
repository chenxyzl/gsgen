# gsgen

gsgen 根据 Go 结构体生成 getter、setter、JSON 编解码、`String` 和 `Clone`。开启 `-b` 后，还会生成 BSON 编解码和 MongoDB 增量更新方法。业务代码负责执行数据库写入。

**v1.3.0 要求 Go 1.27 或更高版本。** 生成器、生成文件和 `gsmodel` 需要配套使用。升级前请阅读[变更清单](CHANGELOG.md)。

## 快速开始

在仓库根目录运行以下命令。Go 工作区包含生成器、运行库和示例三个模块。

```sh
go version
make model
./bin/gsgen_tools version
go test -count=1 ./example/nest ./example/test
```

`make model` 会编译工具并覆盖示例的生成文件。单独为自己的模型目录生成代码时，可执行以下命令。

```sh
./bin/gsgen_tools -d ./model -f .model.go -s -b
```

在其他项目中使用时，需要将同版本的 `github.com/chenxyzl/gsgen/gsmodel` 加入项目依赖或 Go 工作区。启用 BSON 时使用 `go.mongodb.org/mongo-driver/bson`（v1）。

### 定义模型

将下面的代码保存到 `model/player.model.go`。工具会在同一目录写入 `player.model.gen.go` 和 `player.model.bson.go`。修改模型后重新生成，手写业务方法放在其他文件中。

```go
package model

import "github.com/chenxyzl/gsgen/gsmodel"

type Profile struct {
    gsmodel.DirtyModel `bson:"-"`
    name string `bson:"name"`
}

type Player struct {
    gsmodel.DirtyModel `bson:"-"`
    id      int64                       `bson:"_id"`
    profile *Profile                    `bson:"profile,omitempty"`
    scores  *gsmodel.DMap[string, int]  `bson:"scores"`
}
```

- 每行声明一个非导出字段。每个结构体最多有 64 个参与生成的命名字段，带 `bson:"-"` 的命名字段也占一个位置。
- 开启 `-b` 时，每个模型都要嵌入上例中的 `gsmodel.DirtyModel`，并为每个命名字段提供 BSON 标签。标签 `bson:""` 和 `bson:",omitempty"` 使用字段名的小写形式。子模型使用指针，容器使用 `*gsmodel.DList[T]` 和 `*gsmodel.DMap[K, V]`。
- 支持 `_id`、中文等字段名。匿名结构体中的内部导出名不会改变这些字段的默认序列化键。需要固定对外名称时，显式声明 `json` 和 `bson` 标签。
- 普通模型省略 `-b` 和 `DirtyModel`，使用 `AList` 和 `AMap`。两种列表都编码为 BSON 数组，两种映射都编码为 BSON 文档。
- Map 键支持整数、字符串及其同包命名类型。生成器会拒绝不支持的内置键类型，同包命名键的底层类型由 Go 编译器根据 `gsmodel.MapKey` 校验。列表和映射推荐使用对应的 `NewDList`、`NewDMap`、`NewAList`、`NewAMap` 构造函数。

### BSON 字段约束

使用 `-b` 时，生成器会在写出对应文件前检查模型。

- 每个参与持久化的字段必须对应独立的 BSON 键。显式标签和默认推导出的键不能重名，可用 `bson:"-"` 排除字段。
- 静态键名不能含点或 NUL 字符，也不能以 `$` 开头。生成器不支持 `inline`，嵌套模型应使用独立字段名。动态映射键有单独的更新策略，见下文。
- 直接声明的基础类型字段使用值类型，例如 `count int`。脏模型不支持 `count *int`。自定义类型和通过 `-i` 放行的外部类型仍由编译器检查接口约束。

### 编码与空值

生成模型、`AMap` 和 `DMap` 通过 MongoDB Go Driver v1 的 `ProxyBSON` 接口编码。请使用驱动的公开函数，旧代码中的 `x.MarshalBSON()` 应改成 `bson.Marshal(x)`。

| 场景 | 行为 |
| --- | --- |
| `bson.Marshal(x)` | 用于顶层文档。传入类型明确的 nil 模型或容器指针会返回错误；列表是数组而非文档，顶层编码同样返回错误，应嵌套在文档字段中或使用 `bson.MarshalValue` |
| `bson.MarshalValue(x)` | 用于单个值，包括数组。类型明确的 nil 指针编码为 BSON null |
| 嵌套 nil 指针 | 默认写入 null，带 `omitempty` 的字段省略 |
| 非 nil 零值容器 | JSON 和 BSON 均保留空数组或空文档，`Clone()` 后仍为非 nil；四种容器的非 nil 零值均可直接调用 `Set`/`Append` |
| 非指针模型值 `json.Marshal(*m)` | `MarshalJSON` 使用值接收者，与 `ProxyBSON` 一致按字段编码；nil 指针仍编码为 `null` |
| 将 BSON null 解码到 Map 字段 | 指针字段设为 nil，非指针字段清空 |

### 生成增量更新

下面的代码可放在同一包的 `player_test.go` 中。它展示了对已有子对象的字段更新。

```go
package model

import (
    "fmt"

    "go.mongodb.org/mongo-driver/bson"
)

func ExamplePlayer_BuildBson() {
    p := new(Player)
    p.SetProfile(new(Profile))
    p.CleanDirty()

    p.GetProfile().SetName("Lin")
    delta := bson.M{}
    p.BuildBson(delta, "")
    fmt.Println(delta["$set"].(bson.M)["profile.name"])
    // Output: Lin
}
```

从数据库加载模型后调用一次 `CleanDirty()` 建立基线。每次保存时创建新的 `bson.M{}`，再调用 `BuildBson(delta, "")`。如果 `len(delta) == 0`，跳过写入。否则将 `delta` 直接传给 `UpdateOne`，确认写入成功且匹配目标文档后再调用 `CleanDirty()`。写入失败时保留脏标记以便重试。更新已有文档时不要修改根模型的 `_id`。请始终调用模型自身的 `CleanDirty()`；不要直接调用内嵌的 `DirtyModel.CleanDirty()`，否则会跳过子树清理并残留子节点脏位。

| 操作 | 生成的更新 |
| --- | --- |
| `SetProfile(new(Profile))` | `$set` 整个 `profile`，即使新对象没有脏字段 |
| 修改已保存的 `profile.name` | `$set` 对应字段路径 |
| `SetProfile(nil)`，标签带 `omitempty` | `$unset` 删除字段 |
| `SetScores(nil)`，标签未带 `omitempty` | `$set` 为 BSON `null` |
| 设置标量零值 | 默认保留零值，带 `omitempty` 时用 `$unset` |
| 修改列表或映射中的子对象 | 按下标或键写入整个元素 |
| 删除列表元素或清空容器 | `$set` 整个容器 |
| 删除映射元素 | `$unset` 对应键。特殊字符串键和自定义编码的整数键按下文规则重写整个映射 |
| 修改 `bson:"-"` 字段 | 不生成 BSON 更新 |

显式将子对象设为 nil，即使原值已是 nil，也会生成清除操作。这允许只加载部分字段的模型清空数据库中的旧值。只修改 `bson:"-"` 字段也可能使 `IsDirty()` 为 true，因此应以 `len(delta)` 判断是否需要写库。

同一轮内先替换对象再修改其字段，最终会写入整个新对象。一个子对象只能挂在一个位置。重复设置同一个非空对象不会新增更新。替换、移除或清空后可将旧对象挂到其他位置。需要独立副本时可调用 `Clone()`，它通过 JSON 往返复制数据。

## 命令行参数

| 参数 | 用途 |
| --- | --- |
| `-d` / `--dir` | 递归扫描的目录，默认 `model` |
| `-f` / `--file_suffix` | 输入文件后缀，默认 `.model.go`，多个后缀用逗号分隔 |
| `-s` / `--setter` | 导出 setter。默认生成包内 setter，getter 始终导出 |
| `-b` / `--bson` | 启用 BSON 编解码、脏标记和增量更新 |
| `-a` / `--head_annotations` | 追加文件头注释，可重复传入，例如 `-a "// generated model"` |
| `-i` / `--ignore_check_idents` | 放行指定外部类型，例如 `-i github.com/chenxyzl/gsgen/example/common.Common`。支持完整路径（`path`/`path.Type`）、路径末段（`common`/`common.Common`）以及源文件的显式局部名或别名（`mon`/`mon.Common`）精确匹配，不接受不完整后缀。显式别名优先于路径末段推断。多个隐式导入的路径末段相同时，请为模型引用的包指定显式别名。固定依赖也会避开同包顶层声明，包括同包测试及其他工具生成的声明。生成器为被忽略的外部包输出显式别名；若别名与生成代码使用的名字冲突（如 `fmt`、`json`、`bson`、`s`、`data`）或与本包顶层声明重名，会分配安全的局部别名并同步改写类型引用。若无法解析源文件中的局部包名（例如未写别名且包声明名与路径末段不同），会在写出文件前报错，请在源文件 import 中为该包声明显式别名。外部子模型仍需满足生成代码的接口约束 |

完整命令见 [Makefile](Makefile)。输入后缀应避开生成文件和测试文件。

## 父子关系与映射键

- 模型和脏容器共同形成一棵树。重复挂载或将祖先挂到后代时，绑定操作会触发 panic。先移除旧关系再移动对象。列表删除元素后会同步更新后续子节点的下标。
- 普通字符串键按原值拼接 MongoDB 路径。命名字符串即使实现了 `MarshalText` 或 `MarshalKey`，也遵循驱动的字符串优先规则。普通整数键按十进制表示。
- 写入或删除包含点、以 `$` 开头或为空的键时，`DMap` 对整个映射字段生成一次 `$set`。例如 `"a.b"` 会保留为一个键。实现自定义文本或 BSON 键编码的整数键也使用整张映射更新。
- 整张映射写入会覆盖数据库中其他客户端对该字段的并发修改。多写入方应使用版本条件或协调写入。带点或以 `$` 开头的字段名还需 MongoDB 服务端支持，建议使用 MongoDB 5.0 或更高版本。
- 非 nil 的空容器即使带 `omitempty`，也按空数组或空文档写入。要删除字段，需将带 `omitempty` 的容器指针设为 nil。

## 验证

```sh
go test -count=1 -race ./gsgen_tools/... ./gsmodel/... ./example/...
go vet ./gsgen_tools/... ./gsmodel/... ./example/...
go test -run '^$' -bench . -benchmem ./example/nest ./gsmodel
```

默认跳过 MongoDB 实例测试。通过本地环境变量 `GSGEN_TEST_MONGO_URI` 提供测试实例连接串后，执行以下命令。

```sh
go test -count=1 -v -run '^TestMongoUpdates$' ./example/test
```

该测试在 `gsgen_test` 库创建随机命名的集合，插入文档、更新嵌套模型、验证列表重排和带点映射键的写入与删除，最后清理该集合。测试账号需要相应权限。请勿将连接串、密码或本地密钥文件提交到仓库。
