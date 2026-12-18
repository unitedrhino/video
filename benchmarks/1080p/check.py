"""复核四轮的每一路文件、任务组内存采样和画质。校验在计时结束后进行。"""
import argparse
import csv
import json
from pathlib import Path
import re
import statistics
import subprocess
from run import N, ORDER, digest


def run(args):
    """执行本机媒体工具，任意失败均保留错误并终止核对。"""
    proc = subprocess.run(args, capture_output=True, text=True, timeout=180)
    if proc.returncode:
        raise RuntimeError(proc.stderr[-1500:])
    return proc


def decode(path):
    """让 ffprobe 单线程完整解码，逐帧检查分辨率与格式，并统计 I/P/B 帧。"""
    p = run(['ffprobe', '-v', 'error', '-threads', '1', '-select_streams', 'v:0',
             '-show_entries', 'stream=codec_name,profile,r_frame_rate:frame=width,height,pix_fmt,pict_type',
             '-of', 'json', path])
    if p.stderr.strip():
        raise RuntimeError(p.stderr[-600:])
    data = json.loads(p.stdout)
    frames = data['frames']
    if len(frames) != 300 or any((f['width'], f['height'], f['pix_fmt']) != (1920, 1080, 'yuv420p') for f in frames):
        raise RuntimeError(f'{path} 帧数或图像规格有误')
    stream = data['streams'][0]
    kind = 'hevc' if path.suffix == '.h265' else 'h264'
    if stream['codec_name'] != kind or (kind == 'hevc' and stream['r_frame_rate'] != '30/1'):
        raise RuntimeError(f'{path} 编码或输入帧率有误')
    types = [f['pict_type'] for f in frames]
    return {'codec': kind, 'profile': stream['profile'], 'frames': len(frames),
            'types': {t: types.count(t) for t in 'IPB'}, 'I_frames': [i for i, t in enumerate(types) if t == 'I']}


def quality(path, src, log):
    """按显示序号重建共同时间轴。将 H.264 与 HEVC 分别解码，比较全部 300 帧。"""
    filters = ('[0:v]settb=1/30,setpts=N[a];[1:v]settb=1/30,setpts=N[b];'
               '[a][b]psnr=stats_file=-:shortest=1')
    p = run(['ffmpeg', '-hide_banner', '-nostdin', '-xerror', '-filter_complex_threads', '1',
             '-threads', '1', '-r', '30', '-i', path, '-threads', '1', '-r', '30', '-i', src,
             '-filter_complex', filters, '-f', 'null', '-'])
    rows = p.stdout.splitlines()
    if len(rows) != 300 or any(not line.startswith(f'n:{i} ') for i, line in enumerate(rows, 1)):
        raise RuntimeError('PSNR 逐帧编号不完整')
    log.write_text(p.stdout)
    return float(re.search(r'PSNR y:([0-9.]+)', p.stderr)[1])


def read_csv(path):
    """读取一次实验的汇总或采样表。"""
    with path.open() as f:
        return list(csv.DictReader(f))


def main():
    """按 SHA-256 去重，每个不同码流只需独立解码一次。"""
    parser = argparse.ArgumentParser()
    parser.add_argument('directory', type=Path)
    root = parser.parse_args().directory
    src = Path('input.h265')
    meta = {'input': {**decode(src), 'bytes': src.stat().st_size, 'sha256': digest(src)},
            'modes': {}, 'outputs': {}, 'files': 0}
    rows = read_csv(root / 'results.csv')
    expected = [(str(i + 1), mode) for i in range(4) for mode in ORDER[i:] + ORDER[:i]]
    if [(r['round'], r['mode']) for r in rows] != expected:
        raise RuntimeError('轮次顺序和预期不符')
    for row in rows:
        mode = row['mode']
        base = f"{row['round']}-{mode}"
        samples = read_csv(root / f'{base}.csv')
        if len(samples) != int(row['samples']) or max(int(s['live_processes']) for s in samples) != (4 if mode.endswith('4') else 1):
            raise RuntimeError('进程数或采样数有误')
        for key in ('pss_KiB', 'rss_KiB'):
            if max(int(s[key]) for s in samples) != int(row[key]):
                raise RuntimeError('内存采样不一致')
        for i in range(N):
            path = root / f'{base}-{i}.h264'
            sha = digest(path)
            if sha != row['sha256'] or path.stat().st_size != int(row['bytes_per_stream']):
                raise RuntimeError(f'{path} 与跑测记录不一致')
            if sha not in meta['outputs']:
                info = decode(path)
                info.update(bytes=path.stat().st_size, y_psnr=quality(path, src, root / f'{sha[:12]}.psnr'))
                meta['outputs'][sha] = info
            meta['files'] += 1
    for mode in ORDER:
        subset = [r for r in rows if r['mode'] == mode]
        item = {'hashes': sorted(set(r['sha256'] for r in subset))}
        for key in ('cpu_s', 'wall_s', 'pss_KiB', 'rss_KiB'):
            values = [float(r[key]) for r in subset]
            if key.endswith('KiB'):
                values = [v / 1024 for v in values]
            item[key.replace('KiB', 'MiB')] = [min(values), statistics.median(values), max(values)]
        meta['modes'][mode] = item
    result = json.dumps(meta, ensure_ascii=False, indent=2)
    (root / 'check.json').write_text(result + '\n')
    print(result)


if __name__ == '__main__':
    main()
