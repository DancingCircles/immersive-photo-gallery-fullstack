# Immersive Photo Gallery · 沉浸式摄影画廊

**[浏览每日精选](https://dancingcircles.github.io/immersive-photo-gallery-fullstack/)　·　[进入 WebGL 画廊](https://dancingcircles.github.io/immersive-photo-gallery-fullstack/gallery/)　·　[前端开发指南](frontend/README.md)　·　[后端开发指南](backend/README.md)**

从每日精选中打开一张照片，或在 Three.js 作品墙上拖动浏览。点开作品，可以查看摄影师、原始出处和授权信息，也可以阅读 AI 对构图、光线与色彩的解读。

<a href="https://dancingcircles.github.io/immersive-photo-gallery-fullstack/works/work-ece66b30-a867-4c5a-a36a-262260b44272/"><img src="frontend/public/art/demo/17.webp" width="32%" alt="晨雾中的迪尔门野马"></a> <a href="https://dancingcircles.github.io/immersive-photo-gallery-fullstack/works/work-2d3b78b1-afb9-48f9-8a97-a036514b30c2/"><img src="frontend/public/art/demo/08.webp" width="32%" alt="喀拉拉邦的猛禽"></a> <a href="https://dancingcircles.github.io/immersive-photo-gallery-fullstack/works/work-a746ba31-e147-4080-b554-ad86eb6ea9bf/"><img src="frontend/public/art/demo/16.webp" width="32%" alt="瑞士野生红鹿"></a>

上图从左到右为 [Dietmar Rabich](https://commons.wikimedia.org/wiki/File:D%C3%BClmen,_Merfeld,_D%C3%BClmener_Wildpferde_in_der_Wildbahn_--_2016_--_4201.jpg)、[Priyaariyani1982](https://commons.wikimedia.org/wiki/File:Wildlife-photography-in-kerala.jpg)、[Giles Laurent](https://commons.wikimedia.org/wiki/File:014_Wild_Red_Deer_Switzerland_Photo_by_Giles_Laurent.jpg) 的作品。预览图缩放并转为 WebP，遵循 [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/)。点击照片可打开对应的作品详情。

## 逛画廊

- **每日精选**　首页以不同尺寸的卡片排列作品。GSAP 负责从卡片到详情页的转场，关闭详情后回到原来的位置和键盘焦点。
- **空间画廊**　在 3D 和平面视图之间切换，用鼠标拖动、触摸滑动、滚轮或方向键连续浏览。WebGL 不可用时可使用平面视图。
- **作品详情**　每件作品都有独立链接。除了作者与创作说明，部分作品还附有 AI 图像分析和中英文生成提示词。

## 在本地运行

### 只看画廊

准备 Node.js 22.13+ 和 npm 10+，在仓库根目录执行以下命令。

```sh
cd frontend
npm ci
npm run dev
```

打开 [本地首页](http://localhost:3000/) 或 [作品墙](http://localhost:3000/gallery)。默认读取仓库自带的 [20 件作品](frontend/infrastructure/local/fixtures.ts)，无需数据库或 API 密钥。

### 启动内容服务

如需开发作品检索、推荐或采集功能，先启动 Docker，再从仓库根目录打开另一个 PowerShell 终端。

```powershell
cd backend
docker compose up --build -d
pwsh -File scripts/smoke.ps1
```

启动后端后，前端仍默认使用本地快照。要联调，请按[内容模式说明](frontend/README.md#内容架构)设置 `CONTENT_SOURCE=http` 和 `CONTENT_API_BASE_URL`，然后重启前端。结束时在 `backend/` 执行 `docker compose down`。

## 代码与部署

| 目录 | 技术与职责 |
| --- | --- |
| [frontend/](frontend/) | React 19、TypeScript、Three.js、GSAP 和 Vinext，负责展示、交互与同源内容请求 |
| [backend/](backend/) | Go、PostgreSQL 和 MinIO，提供作品 API、推荐、后台采集和图片存储 |
| [内容接口文档](frontend/docs/api/content-api.md) | 前后端约定的请求路径、字段和响应格式 |
| [Pages 工作流](.github/workflows/deploy-github-pages.yml) | 从前端目录构建并发布静态演示 |

**线上演示**使用固定的作品快照。推送到 `main` 的改动涉及 `frontend/` 或 Pages 工作流时，GitHub Actions 会重新发布。只改后端不会触发画廊构建。

**实时内容**需要独立部署 Go API 和后台任务。后端可按关键词、标签和图像解读检索作品，也支持可选的多模态向量检索。配置方法见[后端说明](backend/README.md)。请将密钥和数据库连接信息保存在部署环境中。

## 授权与署名

前端代码和文档使用 [MIT 许可证](frontend/LICENSE)。摄影作品、音乐及第三方资源各有授权条件，详见[作品来源记录](frontend/infrastructure/local/fixtures.ts)和[第三方声明](frontend/THIRD_PARTY_NOTICES.md)。
