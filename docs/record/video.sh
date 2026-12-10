#!/bin/bash
mkdir -p /tmp/home/Pictures
ffmpeg -loglevel error -y -f lavfi -i "gradients=size=960x540:c0=#1a1b26:c1=#7aa2f7:c2=#bb9af7:c3=#f7768e:nb_colors=4:seed=7" -frames:v 1 /tmp/home/Pictures/wallpaper.png
. /work/lib.sh
shot shot-welcome.png
ffmpeg -loglevel error -y -f x11grab -framerate 15 -video_size ${W:=1840}x${H:=1200} -i :99 -c:v libx264 -preset veryfast -crf 18 -pix_fmt yuv420p /work/demo.mp4 &
REC=$!
sleep 1.5
key down down up up
key enter                    # ping with Maya
sleep 2.2
key escape tab down          # campfires: Website relaunch
key enter
sleep 3
type 'Redirects look **good**. Shipping at *noon* tomorow'
sleep 0.5
key enter
sleep 0.9
key up                       # my message, before anyone answers
sleep 0.5
key e
sleep 0.9
key backspace backspace backspace
type 'rrow'
sleep 0.5
key enter
sleep 5.5                    # someone answers
shot shot-campfire.png
key ctrl+j
sleep 0.8
type 'mob'
sleep 0.8
key enter
sleep 2.5
key ctrl+o
sleep 1
key down
sleep 0.4
key enter
sleep 0.8
key enter
sleep 0.8
type 'Wallpaper idea'
sleep 0.4
key enter
sleep 4.5
shot shot-upload.png
key escape tab tab down enter    # a project page
sleep 2.2
shot shot-project.png
key f1
sleep 2.5
shot shot-help.png
key escape
sleep 0.8
kill -INT $REC
wait $REC
ffmpeg -loglevel error -y -i /work/demo.mp4 -vf "fps=10,scale=1100:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=128:stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=4:diff_mode=rectangle" /work/demo.gif
ls -la /work/*.mp4 /work/*.gif /work/*.png
