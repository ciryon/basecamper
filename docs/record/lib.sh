: ${W:=1840} ${H:=1200}
export DISPLAY=:99 LIBGL_ALWAYS_SOFTWARE=1 XDG_RUNTIME_DIR=/tmp/run HOME=/tmp/home
mkdir -p /tmp/run /tmp/home/Downloads && chmod 700 /tmp/run
Xvfb :99 -screen 0 ${W:=1840}x${H:=1200}x24 -nolisten tcp >/dev/null 2>&1 &
sleep 1
BASECAMPER_CONFIG=/work/demo.toml kitty -c /work/kitty.conf -o initial_window_width=$W -o initial_window_height=$H --listen-on unix:/tmp/kitty.sock /work/basecamper --demo >/tmp/kitty.log 2>&1 &
sleep 4
K() { kitty @ --to unix:/tmp/kitty.sock "$@"; }
key() { for k in "$@"; do K send-key "$k"; sleep 0.35; done; }
type() { local s="$1" i; for ((i=0; i<${#s}; i++)); do K send-text -- "${s:i:1}"; sleep 0.055; done; }
shot() { ffmpeg -loglevel error -y -f x11grab -video_size ${W:=1840}x${H:=1200} -i :99 -frames:v 1 "/work/$1"; }
