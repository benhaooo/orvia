# The sandbox image: a small Linux machine the agent works in. It carries what document skills commonly need
# (Python with office libraries, Node with pptxgenjs, docx, react-icons and sharp, LibreOffice and poppler for
# rendering, pandoc, qpdf, Tesseract OCR, Chinese fonts and stand-ins for Office's fonts, .NET for OpenXML-based Word
# skills, a headless Chromium for HTML-to-PDF) and the paths skills written for other agents expect. Skills themselves
# are written in when a sandbox starts.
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

# Node (from the official image) and the libraries JavaScript document skills use.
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

# .NET: the 9 SDK (it reads .slnx solutions) and the 8 runtime (skills target net8.0). Builds write to
# /opt/dotnet-artifacts instead of next to the project, so projects inside the read-only /skills build too, and
# the outputs outlive the skills being rewritten when a sandbox starts.
RUN curl -fsSL https://dot.net/v1/dotnet-install.sh -o /tmp/dotnet-install.sh \
    && bash /tmp/dotnet-install.sh --channel 9.0 --install-dir /usr/share/dotnet \
    && bash /tmp/dotnet-install.sh --channel 8.0 --runtime dotnet --install-dir /usr/share/dotnet \
    && ln -s /usr/share/dotnet/dotnet /usr/local/bin/dotnet && rm /tmp/dotnet-install.sh \
    && printf '<Project>\n  <PropertyGroup>\n    <UseArtifactsOutput>true</UseArtifactsOutput>\n    <ArtifactsPath>/opt/dotnet-artifacts</ArtifactsPath>\n    <UseSharedCompilation>false</UseSharedCompilation>\n  </PropertyGroup>\n</Project>\n' > /Directory.Build.props

# minimax-docx (MiniMax-AI/skills, MIT) runs `dotnet run` on its own C# project; build it once here, at the
# path the skill is written to, so its first use in a sandbox needs no download or compile. Rebuild the image
# after updating that skill.
ARG MINIMAX_SKILLS_REF=02853d885acb1abc157477ce00c4d98a8ed14a71
RUN mkdir -p /tmp/mm /skills \
    && curl -fsSL https://codeload.github.com/MiniMax-AI/skills/tar.gz/$MINIMAX_SKILLS_REF | tar xz -C /tmp/mm --strip-components=1 \
    && cp -r /tmp/mm/skills/minimax-docx /skills/minimax-docx && rm -rf /tmp/mm \
    && find /skills/minimax-docx -exec touch -h -d @0 {} + \
    && dotnet build /skills/minimax-docx/scripts/dotnet --verbosity quiet

# Office's Chinese fonts are not free to ship; previews draw them with Noto CJK, whose glyphs have the same widths,
# so layout checks hold. (Liberation, Carlito, Caladea and URW stand in for Arial, Calibri, Cambria and the like.)
RUN { echo '<?xml version="1.0"?>'; echo '<!DOCTYPE fontconfig SYSTEM "fonts.dtd">'; echo '<fontconfig>'; \
      for f in "Microsoft YaHei" "微软雅黑" "SimHei" "黑体" "DengXian" "等线" "PingFang SC" "苹方"; do \
        echo "<alias><family>$f</family><prefer><family>Noto Sans CJK SC</family></prefer></alias>"; done; \
      for f in "SimSun" "宋体" "NSimSun" "新宋体" "FangSong" "仿宋" "FangSong_GB2312" "仿宋_GB2312" "KaiTi" "楷体" \
               "KaiTi_GB2312" "楷体_GB2312" "方正小标宋简体" "FZXiaoBiaoSong-B05S" "STSong" "华文宋体"; do \
        echo "<alias><family>$f</family><prefer><family>Noto Serif CJK SC</family></prefer></alias>"; done; \
      echo '</fontconfig>'; } > /etc/fonts/conf.d/60-orvia-cjk.conf \
    && fc-cache -f >/dev/null

# matplotlib picks the CJK font by default, so Chinese labels render.
RUN mkdir -p /etc/matplotlib \
    && printf 'font.family: sans-serif\nfont.sans-serif: Noto Sans CJK SC, DejaVu Sans\naxes.unicode_minus: False\n' > /etc/matplotlib/matplotlibrc \
    && python -c "import matplotlib.font_manager as f; f._load_fontmanager(try_read_cache=False)"

# Our layout, and the paths skills written for Claude (claude.ai and Claude Code) refer to.
RUN mkdir -p /workspace/inputs /workspace/outputs /skills /mnt/skills /mnt/user-data /root/.claude \
    && ln -s /skills /mnt/skills/public && ln -s /skills /mnt/skills/user && ln -s /skills /mnt/skills/examples \
    && ln -s /workspace/inputs /mnt/user-data/uploads && ln -s /workspace/outputs /mnt/user-data/outputs \
    && ln -s /skills /root/.claude/skills
# The sandbox service starts commands without the image's environment; login shells (commands run as bash -l)
# read it from here.
RUN env | grep -E '^(LANG|NODE_PATH|PLAYWRIGHT_BROWSERS_PATH|DOTNET_|MSBUILD|PIP_)' | sed 's/^/export /' > /etc/profile.d/orvia-env.sh

WORKDIR /workspace
CMD ["sleep", "infinity"]
