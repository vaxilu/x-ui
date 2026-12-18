#!/bin/bash
# 旧版（0.3.x）的 x-ui update 会执行 main 分支上的这个文件，只用来提示，不能删除

cat >&2 <<'EOF'
旧版 x-ui（0.3.x）不能直接升级到新版，本次没有做任何改动，旧版可以继续使用。

安装新版面板：
  bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/main/install-panel.sh)
EOF
exit 1
