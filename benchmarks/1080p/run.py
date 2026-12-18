"""Linux 1080p 软件转码对照。用四个逻辑 CPU，输出至全新的工作目录。"""
import argparse
import csv
import hashlib
import os
from pathlib import Path
import resource
import statistics
import subprocess
import time

# 四路各自解码和编码，没有同源转发或输出复用。
N = 4
ORDER = ('cli4', 'lib4', 'lib1', 'go1')


def cli(src, crf, output):
    """按单线程解码、单线程编码生成一路 ffmpeg 命令。"""
    return ['ffmpeg', '-nostdin', '-hide_banner', '-v', 'error', '-xerror',
            '-filter_threads', '1', '-threads:v', '1', '-f', 'hevc', '-framerate', '30', '-i', src,
            '-c:v', 'libx264', '-threads:v', '1', '-preset', 'veryfast', '-tune', 'zerolatency',
            '-profile:v', 'main', '-g', '60', '-bf', '0', '-sc_threshold', '0', '-crf', crf,
            '-fps_mode', 'passthrough', '-pix_fmt', 'yuv420p', '-f', 'h264', output]


def commands(mode, src, crf, files):
    """为同一批任务选择命令行、相同调库程序的四进程/单进程、纯 Go 单进程。"""
    if mode == 'cli4':
        return [cli(src, crf, f) for f in files]
    if mode == 'lib4':
        return [['./avbench', src, crf, f] for f in files]
    if mode == 'lib1':
        return [['./avbench', src, crf, *files]]
    if mode == 'go1':
        return [['./gobench', src, *files]]
    raise ValueError(mode)


def memory(pid):
    """按 KiB 读取当前 PSS 与 RSS，进程刚好退出则不再计入。"""
    try:
        lines = Path(f'/proc/{pid}/smaps_rollup').read_text().splitlines()
    except (FileNotFoundError, ProcessLookupError):
        return 0, 0
    sizes = {k: int(v.split()[0]) for line in lines if line.startswith(('Rss:', 'Pss:'))
             for k, v in [line.split(':', 1)]}
    if not sizes:
        return 0, 0
    return sizes['Pss'], sizes['Rss']


def spent():
    """取所有已退出子进程的累计 CPU 秒数。"""
    t = resource.getrusage(resource.RUSAGE_CHILDREN)
    return t.ru_utime + t.ru_stime


def measure(cmds, cpus, samples):
    """包含启动、读入及写出，记录任务组同一轮采样的 PSS 之和，排除采样器本身。"""
    children = []
    rows = []
    base = spent()
    env = dict(os.environ, GOMAXPROCS='4')
    start = time.monotonic()
    try:
        for cmd in cmds:
            children.append(subprocess.Popen(['taskset', '-c', cpus, *cmd], env=env))
        while True:
            active = [p for p in children if p.poll() is None]
            if not active:
                break
            now = time.monotonic()
            if now - start > 300:
                raise TimeoutError(cmds[0][0])
            if not rows or now - start - rows[-1][0] >= 0.05:
                values = [memory(p.pid) for p in active]
                rows.append((now - start, len(active), sum(v[0] for v in values), sum(v[1] for v in values)))
            time.sleep(0.003)
        elapsed = time.monotonic() - start
        cpu = spent() - base
        if any(p.returncode for p in children) or len(rows) < 2 or max(r[2] for r in rows) == 0:
            raise RuntimeError('转码或内存采样失败')
    finally:
        for p in children:
            if p.poll() is None:
                p.kill()
            p.wait()
    with samples.open('w') as f:
        w = csv.writer(f)
        w.writerow(['elapsed_s', 'live_processes', 'pss_KiB', 'rss_KiB'])
        w.writerows(rows)
    return round(cpu, 6), round(elapsed, 6), max(r[2] for r in rows), max(r[3] for r in rows), len(rows)


def digest(file):
    """返回文件 SHA-256，用于识别每个输出和检查重复运行。"""
    return hashlib.sha256(file.read_bytes()).hexdigest()


def main():
    """每轮轮换起始方案，按各自的四轮中位数比较。"""
    parser = argparse.ArgumentParser()
    parser.add_argument('cpus', help='taskset 可用的四个逻辑 CPU')
    parser.add_argument('crf', help='三种 libx264 方案统一使用的 CRF')
    parser.add_argument('directory', type=Path, help='尚不存在的输出目录')
    args = parser.parse_args()
    src = Path('input.h265')
    root = args.directory
    root.mkdir()
    results = {mode: [] for mode in ORDER}
    print('input sha256', digest(src), flush=True)
    with (root / 'results.csv').open('w') as f:
        writer = csv.writer(f)
        writer.writerow(['round', 'mode', 'cpu_s', 'wall_s', 'pss_KiB', 'rss_KiB', 'samples', 'bytes_per_stream', 'sha256'])
        for j in range(len(ORDER)):
            for mode in ORDER[j:] + ORDER[:j]:
                name = f'{j + 1}-{mode}'
                files = [root / f'{name}-{k}.h264' for k in range(N)]
                stats = measure(commands(mode, src, args.crf, files), args.cpus, root / f'{name}.csv')
                hashes = {digest(p) for p in files}
                if len(hashes) != 1 or not files[0].stat().st_size:
                    raise RuntimeError('同组各路输出不一致')
                results[mode].append(stats)
                row = [j + 1, mode, *stats, files[0].stat().st_size, hashes.pop()]
                writer.writerow(row)
                f.flush()
                print(*row, flush=True)
    for mode, samples in results.items():
        print(mode, 'CPU s / wall s / PSS MiB / RSS MiB',
              *(round(statistics.median(column) / (1024 if k >= 2 else 1), 3)
                for k, column in enumerate(list(zip(*samples))[:4])))


if __name__ == '__main__':
    main()
