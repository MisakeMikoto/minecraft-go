# Terminal Minecraft (Go)

这是 `minecraft.js` 的 Go 版本，保留了程序化地形、方块破坏/放置、碰撞、飞行模式、鼠标输入及 ANSI 真彩色终端渲染。

## 运行

需要 Go 1.22 或更新版本，以及支持 ANSI 真彩色和交互输入的终端：

```powershell
go mod download
go run .
```

也可以编译后运行：

```powershell
go build -o minecraft.exe .
.\minecraft.exe
```

操作方式会在启动画面中显示。Windows 建议使用 Windows Terminal。
