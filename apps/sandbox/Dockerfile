# 沙箱镜像：供智能体工作的小型 Linux 环境，预装文档类技能常用依赖
#（Python 办公库、Node 及 pptxgenjs/docx/react-icons/sharp、用于渲染的 LibreOffice 与 poppler、
# pandoc、qpdf、Tesseract OCR、中文字体及 Office 替代字体、OpenXML Word 技能所需的 .NET、
# 用于 HTML 转 PDF 的无头 Chromium），并建好其他智能体技能约定的目录路径；技能本身在沙箱启动时写入。
FROM node:22-bookworm-slim AS node

FROM python:3.12-slim-bookworm

ENV DEBIAN_FRONTEND=noninteractive LANG=C.UTF-8 PIP_NO_CACHE_DIR=1 PIP_DISABLE_PIP_VERSION_CHECK=1 \
    NODE_PATH=/usr/local/lib/node_modules PLAYWRIGHT_BROWSERS_PATH=/opt/ms-playwright \
    DOTNET_ROOT=/usr/share/dotnet DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_NOLOGO=1 DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1 \
    DOTNET_CLI_UI_LANGUAGE=en DOTNET_CLI_USE_MSBUILD_SERVER=0 MSBUILDDISABLENODEREUSE=1

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        libreoffice-impress libreoffice-writer libreoffice-calc \
        poppler-utils qpdf pandoc tesseract-ocr tesseract-ocr-chi-sim \
        fonts-noto-cjk fonts-dejavu-core fonts-wqy-microhei \
        fonts-liberation fonts-crosextra-carlito fonts-crosextra-caladea fonts-urw-base35 \
        curl ca-certificates git unzip zip jq \
    && rm -rf /var/lib/apt/lists/* /usr/share/doc /usr/share/man

# 来自官方镜像的 Node 及 JavaScript 文档技能所需依赖。
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
    && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx \
    && npm install -g --no-fund --no-audit pptxgenjs docx exceljs playwright react react-dom react-icons sharp \
    && npx playwright install --with-deps --only-shell chromium \
    && npm cache clean --force && rm -rf /var/lib/apt/lists/*

RUN pip install \
        python-pptx python-docx openpyxl xlsxwriter pandas matplotlib pillow pypdf pdfplumber reportlab \
        "markitdown[pptx,docx,xlsx,pdf]" defusedxml lxml pdf2image pytesseract

# .NET：安装 9 SDK（用于解析 .slnx 解决方案）和 8 运行时（技能目标框架为 net8.0）。构建产物统一输出到
# /opt/dotnet-artifacts 而非项目目录旁，这样只读挂载的 /skills 中的项目也能构建，且产物不会在沙箱启动重写技能时被覆盖。
RUN curl -fsSL https://dot.net/v1/dotnet-install.sh -o /tmp/dotnet-install.sh \
    && bash /tmp/dotnet-install.sh --channel 9.0 --install-dir /usr/share/dotnet \
    && bash /tmp/dotnet-install.sh --channel 8.0 --runtime dotnet --install-dir /usr/share/dotnet \
    && ln -s /usr/share/dotnet/dotnet /usr/local/bin/dotnet && rm /tmp/dotnet-install.sh \
    && printf '<Project>\n  <PropertyGroup>\n    <UseArtifactsOutput>true</UseArtifactsOutput>\n    <ArtifactsPath>/opt/dotnet-artifacts</ArtifactsPath>\n    <UseSharedCompilation>false</UseSharedCompilation>\n  </PropertyGroup>\n</Project>\n' > /Directory.Build.props

# minimax-docx（MiniMax-AI/skills，MIT）会对自带的 C# 项目执行 `dotnet run`；提前在技能写入路径下构建一次，
# 沙箱内首次使用时就无需联网下载或编译。更新该技能后需要重新构建镜像。
ARG MINIMAX_SKILLS_REF=02853d885acb1abc157477ce00c4d98a8ed14a71
RUN mkdir -p /tmp/mm /skills \
    && curl -fsSL https://codeload.github.com/MiniMax-AI/skills/tar.gz/$MINIMAX_SKILLS_REF | tar xz -C /tmp/mm --strip-components=1 \
    && cp -r /tmp/mm/skills/minimax-docx /skills/minimax-docx && rm -rf /tmp/mm \
    && find /skills/minimax-docx -exec touch -h -d @0 {} + \
    && dotnet build /skills/minimax-docx/scripts/dotnet --verbosity quiet

# Office 商业中文字体无法免费随镜像分发，预览时用字宽一致的 Noto CJK 替代以保证排版检查准确
#（Liberation、Carlito、Caladea 和 URW 分别替代 Arial、Calibri、Cambria 等西文字体）。
RUN { echo '<?xml version="1.0"?>'; echo '<!DOCTYPE fontconfig SYSTEM "fonts.dtd">'; echo '<fontconfig>'; \
      for f in "Microsoft YaHei" "微软雅黑" "SimHei" "黑体" "DengXian" "等线" "PingFang SC" "苹方"; do \
        echo "<alias><family>$f</family><prefer><family>Noto Sans CJK SC</family></prefer></alias>"; done; \
      for f in "SimSun" "宋体" "NSimSun" "新宋体" "FangSong" "仿宋" "FangSong_GB2312" "仿宋_GB2312" "KaiTi" "楷体" \
               "KaiTi_GB2312" "楷体_GB2312" "方正小标宋简体" "FZXiaoBiaoSong-B05S" "STSong" "华文宋体"; do \
        echo "<alias><family>$f</family><prefer><family>Noto Serif CJK SC</family></prefer></alias>"; done; \
      echo '</fontconfig>'; } > /etc/fonts/conf.d/60-orvia-cjk.conf \
    && fc-cache -f >/dev/null

# 让 matplotlib 默认选用 CJK 字体，确保中文标签正常渲染。
RUN mkdir -p /etc/matplotlib \
    && printf 'font.family: sans-serif\nfont.sans-serif: Noto Sans CJK SC, DejaVu Sans\naxes.unicode_minus: False\n' > /etc/matplotlib/matplotlibrc \
    && python -c "import matplotlib.font_manager as f; f._load_fontmanager(try_read_cache=False)"

# Orvia 目录布局，以及兼容为 Claude（claude.ai 与 Claude Code）编写的技能所引用的路径。
RUN mkdir -p /workspace/inputs /workspace/outputs /skills /mnt/skills /mnt/user-data /root/.claude \
    && ln -s /skills /mnt/skills/public && ln -s /skills /mnt/skills/user && ln -s /skills /mnt/skills/examples \
    && ln -s /workspace/inputs /mnt/user-data/uploads && ln -s /workspace/outputs /mnt/user-data/outputs \
    && ln -s /skills /root/.claude/skills
# 沙箱服务启动命令时不带镜像的环境变量，登录 shell（以 bash -l 执行的命令）会从这里读取。
RUN env | grep -E '^(LANG|NODE_PATH|PLAYWRIGHT_BROWSERS_PATH|DOTNET_|MSBUILD|PIP_)' | sed 's/^/export /' > /etc/profile.d/orvia-env.sh

WORKDIR /workspace
CMD ["sleep", "infinity"]
