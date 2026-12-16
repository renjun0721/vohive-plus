#!/bin/sh
set -eu
component=vohive-local-translation
image=vohive-local-translation:0.1.39
model_data=${VOHIVE_LOCAL_TRANSLATION_DATA:-/mnt/sata2-4/vohive-local-translation}
source_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
case "${1:-}" in
 build) docker build -t "$image" "$source_dir" ;;
 prepare)
  mkdir -p "$model_data/models" "$model_data/benchmarks"
  docker run --rm --cpus=2 --memory=2g --memory-swap=2g --pids-limit=256 -v "$model_data:/data" "$image" python prepare_models.py
  docker run --rm --network none --cpus=2 --memory=2g --memory-swap=2g --pids-limit=256 -v "$model_data:/data" "$image" python convert_models.py ;;
 start)
  if docker inspect "$component" >/dev/null 2>&1; then
   test "$(docker inspect -f '{{ index .Config.Labels "vohive.component" }}' "$component")" = local-translation
   docker update --restart unless-stopped "$component" >/dev/null
   if test "$(docker inspect -f '{{.State.Running}}' "$component")" != true; then
    docker start "$component"
   fi
   exit 0
  fi
  test -f "$model_data/models/mt-en-zh/ct2/model.bin"
  test -f "$model_data/models/mt-zh-en/ct2/model.bin"
  docker run -d --name "$component" --restart unless-stopped --label vohive.component=local-translation --network host \
   --cpus=2 --memory=2300m --memory-swap=2300m --pids-limit=256 --read-only --user 65534:65534 \
   --cap-drop ALL --security-opt no-new-privileges -v "$model_data/models:/data/models:ro" "$image" ;;
 stop)
  test "$(docker inspect -f '{{ index .Config.Labels "vohive.component" }}' "$component")" = local-translation
  docker stop "$component"
  docker rm "$component" ;;
 status) curl -fsS --max-time 3 http://127.0.0.1:18778/health ;;
 *) echo '用法：run-local.sh build|prepare|start|stop|status' >&2; exit 2 ;;
esac
