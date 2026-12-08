# 准备知识库模型

桌面安装包不包含模型权重。默认嵌入模型下载约 95,827,648 字节（约 91 MiB），可选排序模型约 2,271,071,852 字节（约 2.12 GiB）。

## 首次使用

1. 联网后，打开 **Settings → Knowledge** 并上传文档。首次上传会提示准备嵌入模型。
2. 等待摄入完成，再搜索文档。下载时长取决于网络，页面显示当前阶段。
3. 如需重排序，点击 **Download model**。排序模型未就绪时，搜索使用混合检索，结果会显示该模式。

若下载失败，检查网络和磁盘空间。在模型提示处点击 **Retry**（排序模型为 **Retry preparation**），然后重新上传摄入失败的文档。

## 提前准备离线使用

如果使用命令行，在联网时运行：

```bash
nexus kb prepare
```

如果还需要排序模型，运行：

```bash
nexus kb prepare --reranker
```

完成准备后，可以断网并继续使用已缓存的模型。模型缓存在 `~/.agentnexus/models/` 下，目录名由模型仓库名把 `/` 替换为 `_` 得到，例如：

```
~/.agentnexus/models/BAAI_bge-small-zh-v1.5
~/.agentnexus/models/BAAI_bge-reranker-v2-m3
```

`AGENTNEXUS_HOME` 可改变该根目录。迁移到离线机器时，同时保留模型缓存和 AgentNexus 应用数据。

模型缺失时不会阻止检索：嵌入侧会使用确定性的 512 维哈希向量，排序侧会退回混合检索。哈希向量只适合作为降级方案，需要语义质量时请先运行 `nexus kb prepare`。
