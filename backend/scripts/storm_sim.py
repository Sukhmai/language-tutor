"""Word Storm difficulty-system simulator.

Offline tool for comparing difficulty ramps (backend/internal/storm/ramp.go
and candidates) against synthetic learners. Not imported by any service.

A learner is (rank, s): P(correct | word) is a logistic over ln(rank), 50% at
`rank`, sharpness `s` (small = tight knowledge boundary). Each learner plays
RUNS consecutive runs under each system with the real Storm rules (3:00
clock, -10s per miss, combo bonuses at 5/12/20/30). Persisting systems carry
a Bayesian ability posterior between runs, like a localStorage estimate.

Run (needs numpy; the analyzer venv has it):
    analyzer/.venv/bin/python backend/scripts/storm_sim.py [users_per_cell]
    ... storm_sim.py dist|dials|theory [users]    # focused experiments
Env: STORM_CAP (pool size), STORM_MAXWORDS, STORM_TAIL_EVERY/STORM_TAIL_SECS.
The production picker is backend/internal/storm/ramp.go; "plateau" systems
here are what it implements (see docs/word-storm.md).

To try a new system, add an entry to SYSTEMS and a branch in play().
"""
import bisect, math, sys, random
import numpy as np

import os

# Pool size and run length are overridable so "no ceiling" scenarios can use
# the whole lexicon: STORM_CAP=9000 STORM_MAXWORDS=300.
CAP = int(os.environ.get("STORM_CAP", 6000))
LN = [math.log(r) for r in range(1, CAP + 1)]
GUESS, SLIP = 0.02, 0.03
TC, TM, MALUS, CLOCK = 3.0, 4.0, 10.0, 180.0
MAXWORDS = int(os.environ.get("STORM_MAXWORDS", 150))
COMBO = [(5, 3), (12, 5), (20, 7), (30, 10)]
# Past streak 30 the game gives TAIL_SECS every TAIL_EVERY answers (real: 10/10).
TAIL_EVERY = int(os.environ.get("STORM_TAIL_EVERY", 10))
TAIL_SECS = int(os.environ.get("STORM_TAIL_SECS", 10))
GRID = np.linspace(3.0, 9.5, 131)
S_ASSUMED = 0.7


def combo_bonus(st):
    if st >= 30:
        return TAIL_SECS if (st - 30) % TAIL_EVERY == 0 else 0
    for at, b in COMBO:
        if st == at:
            return b
    return 0


def p_true(theta, s, lr):
    return GUESS + (1 - GUESS - SLIP) / (1 + math.exp(-(theta - lr) / s))


def nearest(used, tl):
    tl = min(max(tl, 0.0), LN[-1])
    at = bisect.bisect_left(LN, tl)
    lo, hi = at - 1, at
    while lo >= 0 and used[lo]:
        lo -= 1
    while hi < CAP and used[hi]:
        hi += 1
    if lo < 0:
        return hi
    if hi >= CAP:
        return lo
    return lo if tl - LN[lo] <= LN[hi] - tl else hi


def posterior_prior():
    p = np.exp(-0.5 * ((GRID - math.log(400)) / 1.3) ** 2)
    return p / p.sum()


def post_update(post, lr, ok):
    pc = GUESS + (1 - GUESS - SLIP) / (1 + np.exp(-(GRID - lr) / S_ASSUMED))
    post = post * (pc if ok else 1 - pc)
    return post / post.sum()


def post_carry(post):
    m = (post * GRID).sum()
    v = (post * (GRID - m) ** 2).sum()
    sd = max(math.sqrt(v + 0.01), 0.25)
    p = np.exp(-0.5 * ((GRID - m) / sd) ** 2)
    return p / p.sum()


JIT = 0.3
START = math.log(15)
G_END = math.log(3000)
DELTA = 0.7
N_END = 40


def f_shape(n, gamma, n_end=N_END):
    if n <= n_end:
        return (n / n_end) ** gamma
    return 1 + gamma * (n - n_end) / n_end


def play(theta, s, system, state, rng, off=None):
    """One run. Returns dict of metrics. `state` holds persisted posterior.

    off: optional per-word offsets (ln-rank units, indexed by pool position)
    modelling spotty knowledge: word i behaves as if it had rank*exp(off[i]).
    system["sigma_run"]: sd of a per-run shift applied to the whole ramp
    (positive = harder run), the "luck of the draw" knob.
    """
    shift = rng.gauss(0, system.get("sigma_run", 0.0))
    # system["sigma_slope"]: lognormal sd of a per-run multiplier on how fast
    # the ramp climbs. Score ~ words-to-reach-your-level ~ 1/slope, so this is
    # the knob that gives a multiplicative (slot-machine) tail.
    slope = math.exp(rng.gauss(0, system.get("sigma_slope", 0.0)))
    # system["jit"]: half-width (ln-rank, uniform) of the per-word spread
    # around the ramp pointer; the "spread around the edge" knob.
    jit = system.get("jit", JIT)
    used = bytearray(CAP)
    clock, streak, score, best = CLOCK, 0, 0, 0
    picks, probs = [], []
    kind = system["kind"]
    post = state.get("post")
    if kind == "anchored":
        if post is None or not system["persist"]:
            post = posterior_prior()
        else:
            post = post_carry(post)
    t = START
    n = 0
    while clock > 0 and n < MAXWORDS:
        if kind == "current":
            tl = math.log(3 * 1.19 ** n * (0.65 + 0.7 * rng.random()))
        elif kind == "stair":
            tl = t + (rng.random() * 2 - 1) * 0.2
        else:
            if n > 0:
                th_hat = float((post * GRID).sum())
                E = system["lam"] * (th_hat + DELTA) + (1 - system["lam"]) * G_END
                g = system["gamma"]
                ne = system.get("n_end", N_END)
                inc = max(0.02, (E - START) * (f_shape(n, g, ne) - f_shape(n - 1, g, ne))) * slope
                t += inc
            ptr = t
            if "plateau" in system:
                # Hold the pointer at (estimated level + plateau) instead of
                # climbing past it: the "stay at your edge" design.
                ptr = min(t, float((post * GRID).sum()) + system["plateau"])
            tl = ptr + shift + (rng.random() * 2 - 1) * jit
        idx = nearest(used, tl)
        used[idx] = 1
        lr = LN[idx]
        p = p_true(theta, s, lr + (off[idx] if off is not None else 0.0))
        ok = rng.random() < p
        picks.append(idx)
        probs.append(p)
        n += 1
        if ok:
            clock -= TC
            streak += 1
            score += 1
            best = max(best, streak)
            clock += combo_bonus(streak)
        else:
            clock -= TM + MALUS
            streak = 0
        if kind == "stair":
            t += 0.08 if ok else -0.4
            t = max(t, math.log(5))
        if kind == "anchored":
            post = post_update(post, lr, ok)
    if kind == "anchored":
        state["post"] = post
    pr = np.array(probs)
    return dict(score=score, best=best, picks=picks, n=n,
                frontier=float(((pr >= .25) & (pr <= .85)).mean()),
                comfy=float((pr > .85).mean()), hopeless=float((pr < .25).mean()),
                zone_n=int(((pr >= .25) & (pr <= .85)).sum()), comfy_n=int((pr > .85).sum()),
                late_p=float(pr[20:].mean()) if len(pr) > 20 else float("nan"),
                slope=slope, maxrank=max(picks) + 1)


SYSTEMS = {
    "current 3*1.19^n": dict(kind="current"),
    "stair (stateless)": dict(kind="stair"),
    "anchored L=0 (fixed)": dict(kind="anchored", lam=0.0, persist=True, gamma=1.0),
    "anchored L=.5": dict(kind="anchored", lam=0.5, persist=True, gamma=1.0),
    "anchored L=.75": dict(kind="anchored", lam=0.75, persist=True, gamma=1.0),
    "anchored L=1": dict(kind="anchored", lam=1.0, persist=True, gamma=1.0),
    "L=.75 NO persist": dict(kind="anchored", lam=0.75, persist=False, gamma=1.0),
    "L=.75 concave": dict(kind="anchored", lam=0.75, persist=True, gamma=0.7),
}
PROFILES = [(r, s, f"{r}{'t' if s < 0.7 else 'l'}") for r in (600, 1500, 3000, 5500) for s in (0.5, 1.0)]
RUNS = 10


def jaccard(a, b):
    a, b = set(a), set(b)
    return len(a & b) / len(a | b)


def simulate(users, seed=1):
    out = {}
    for name, sysd in SYSTEMS.items():
        for rank, s, label in PROFILES:
            rng = random.Random(f"{seed}-{name}-{label}")
            cv, first, second, later, fr, co, ho, ov, wall, best = [], [], [], [], [], [], [], [], [], []
            for u in range(users):
                state = {}
                scores, prev12 = [], None
                for r in range(RUNS):
                    th = math.log(rank) + rng.gauss(0, 0.12)
                    m = play(th, s, sysd, state, rng)
                    scores.append(m["score"])
                    if r == 0: first.append(m["score"])
                    elif r == 1: second.append(m["score"])
                    else:
                        later.append(m["score"]); fr.append(m["frontier"]); co.append(m["comfy"])
                        ho.append(m["hopeless"]); wall.append(m["maxrank"]); best.append(m["best"])
                        if prev12 is not None:
                            ov.append(jaccard(prev12, m["picks"][:12]))
                    prev12 = m["picks"][:12]
                tail = np.array(scores[2:], float)
                cv.append(tail.std() / max(tail.mean(), 1e-9))
            out[(name, label)] = dict(cv=np.mean(cv), r1=np.mean(first), r2=np.mean(second),
                                      later=np.mean(later), fr=np.mean(fr), co=np.mean(co),
                                      ho=np.mean(ho), ov=np.mean(ov), best=np.mean(best), wall=np.mean(wall))
    return out


DIST_SYSTEMS = {
    "current": dict(kind="current"),
    "L.75 luck0": dict(kind="anchored", lam=0.75, persist=True, gamma=1.0, sigma_run=0.0),
    "L.75 luck.4": dict(kind="anchored", lam=0.75, persist=True, gamma=1.0, sigma_run=0.4),
    "L.75 luck.8": dict(kind="anchored", lam=0.75, persist=True, gamma=1.0, sigma_run=0.8),
    "L.75 slope.3": dict(kind="anchored", lam=0.75, persist=True, gamma=1.0, sigma_slope=0.3),
    "L.75 slope.5": dict(kind="anchored", lam=0.75, persist=True, gamma=1.0, sigma_slope=0.5),
    "L.25 slope.3": dict(kind="anchored", lam=0.25, persist=True, gamma=1.0, sigma_slope=0.3),
    "L0 slope.3": dict(kind="anchored", lam=0.0, persist=True, gamma=1.0, sigma_slope=0.3),
}
# (label, s, per-word offset sd): even knowledge vs spotty knowledge.
KNOWLEDGE = [("even", 0.5, 0.0), ("spotty", 0.6, 1.0)]
DIST_THETAS = (600, 1500, 3000, 5500)


def distributions(users, seed=1):
    """Percentiles of score / best streak pooled over runs 3-10, per cell."""
    print(f"CAP={CAP} MAXWORDS={MAXWORDS} users={users}")
    for klabel, s, sw in KNOWLEDGE:
        print(f"\n##### knowledge: {klabel} (s={s}, per-word sd={sw})")
        print(f"{'theta':>6s} {'system':13s} {'score p10/p50/p90/p99':>24s} {'p90/p50':>8s} "
              f"{'streak p50/p90/p99/max':>24s}")
        for rank in DIST_THETAS:
            for name, sysd in DIST_SYSTEMS.items():
                rng = random.Random(f"{seed}-{klabel}-{rank}-{name}")
                sc, bs = [], []
                for u in range(users):
                    off = None
                    if sw:
                        off = np.random.default_rng(hash((seed, u, rank)) & 0xFFFFFFFF).normal(0, sw, CAP).tolist()
                    state = {}
                    for r in range(RUNS):
                        th = math.log(rank) + rng.gauss(0, 0.12)
                        m = play(th, s, sysd, state, rng, off)
                        if r >= 2:
                            sc.append(m["score"]); bs.append(m["best"])
                p = np.percentile(sc, [10, 50, 90, 99]); b = np.percentile(bs, [50, 90, 99, 100])
                print(f"{rank:6d} {name:13s} {p[0]:6.0f}/{p[1]:.0f}/{p[2]:.0f}/{p[3]:.0f}".ljust(45)
                      + f"{p[2] / p[1]:8.2f}   {b[0]:.0f}/{b[1]:.0f}/{b[2]:.0f}/{b[3]:.0f}")


def collect(rank, s, sw, sysd, users, seed, tag):
    """Runs 3-10 of `users` learners, as a list of play() result dicts."""
    rng = random.Random(f"{seed}-{tag}-{rank}")
    out = []
    for u in range(users):
        off = None
        if sw:
            off = np.random.default_rng(hash((seed, u, rank)) & 0xFFFFFFFF).normal(0, sw, CAP).tolist()
        state = {}
        for r in range(RUNS):
            m = play(math.log(rank) + rng.gauss(0, 0.12), s, sysd, state, rng, off)
            if r >= 2:
                out.append(m)
    return out


def dials(users, seed=1):
    """Dial B (word spread) in isolation, then Dial A (pace) split by speed."""
    print(f"CAP={CAP} MAXWORDS={MAXWORDS} users={users}")
    base = dict(kind="anchored", lam=0.75, persist=True, gamma=1.0)
    print("\n######## DIAL B: per-word spread (jit), no pace variation")
    print(f"{'know':6s} {'theta':>5s} {'jit':>4s} {'score p10/p50/p90/p99':>22s} {'streak p50/p90/p99':>19s} "
          f"{'zone%':>6s} {'comfy%':>6s} {'hopeless%':>9s} {'zone_n':>6s}")
    for klabel, s, sw in KNOWLEDGE:
        for rank in (600, 3000, 5500):
            for jit in (0.3, 0.6, 1.0, 1.5):
                rs = collect(rank, s, sw, dict(base, jit=jit), users, seed, f"B{klabel}{jit}")
                sc = np.percentile([m["score"] for m in rs], [10, 50, 90, 99])
                bs = np.percentile([m["best"] for m in rs], [50, 90, 99])
                print(f"{klabel:6s} {rank:5d} {jit:4.1f} {sc[0]:6.0f}/{sc[1]:.0f}/{sc[2]:.0f}/{sc[3]:.0f}".ljust(36)
                      + f"{bs[0]:7.0f}/{bs[1]:.0f}/{bs[2]:.0f}".ljust(20)
                      + f"{100 * np.mean([m['frontier'] for m in rs]):6.0f}"
                      f"{100 * np.mean([m['comfy'] for m in rs]):7.0f}"
                      f"{100 * np.mean([m['hopeless'] for m in rs]):10.0f}"
                      f"{np.mean([m['zone_n'] for m in rs]):7.1f}")
    print("\n######## DIAL A: pace (sigma_slope=.5) split by this run's speed multiplier")
    print("'fast ramp' = top 20% of speed multipliers, 'slow ramp' = bottom 20%")
    print(f"{'know':6s} {'theta':>5s} {'group':>10s} {'score':>6s} {'best streak':>11s} {'answers':>8s} "
          f"{'comfy_n':>8s} {'zone_n':>7s} {'zone%':>6s}")
    for klabel, s, sw in KNOWLEDGE:
        for rank in (600, 3000, 5500):
            rs = collect(rank, s, sw, dict(base, sigma_slope=0.5), users, seed, f"A{klabel}")
            sl = np.array([m["slope"] for m in rs])
            lo, hi = np.percentile(sl, [20, 80])
            groups = [("slow ramp", sl <= lo), ("middle", (sl > lo) & (sl < hi)), ("fast ramp", sl >= hi)]
            for gname, mask in groups:
                g = [m for m, k in zip(rs, mask) if k]
                n = np.mean([m["n"] for m in g])
                print(f"{klabel:6s} {rank:5d} {gname:>10s} {np.mean([m['score'] for m in g]):6.1f} "
                      f"{np.mean([m['best'] for m in g]):11.1f} {n:8.1f} "
                      f"{np.mean([m['comfy_n'] for m in g]):8.1f} {np.mean([m['zone_n'] for m in g]):7.1f} "
                      f"{100 * np.mean([m['frontier'] for m in g]):6.0f}")


def theory(users, seed=1):
    """'Warm up on known words, ramp to my edge, then hold there' (plateau),
    at a few heights, vs the wall design. One learner who knows ~1700 words."""
    base = dict(kind="anchored", lam=1.0, persist=True, gamma=1.0)
    systems = {
        "wall (climbs past edge)": dict(base, lam=0.75),
        "plateau at edge": dict(base, plateau=0.0, n_end=20),
        "plateau 0.35 below": dict(base, plateau=-0.35, n_end=20),
        "plateau 0.7 below": dict(base, plateau=-0.7, n_end=20),
    }
    learners = [("sharp, no gaps (s=.35)", 0.35, 0.0), ("typical, gappy (s=.5, gaps .8)", 0.5, 0.8)]
    print(f"CAP={CAP} MAXWORDS={MAXWORDS} users={users}  learner level=1700")
    for llabel, s, sw in learners:
        print(f"\n##### {llabel}")
        print(f"{'system':25s} {'p(late)':>7s} {'answers':>7s} {'score p10/50/90/99':>20s} "
              f"{'streak p50/p90/p99':>19s} {'runs>=12':>8s} {'>=20':>5s} {'>=30':>5s}")
        for name, sysd in systems.items():
            rs = collect(1700, s, sw, sysd, users, seed, f"T{llabel}{name}")
            sc = np.percentile([m["score"] for m in rs], [10, 50, 90, 99])
            bs = np.percentile([m["best"] for m in rs], [50, 90, 99])
            best = np.array([m["best"] for m in rs])
            lp = np.nanmean([m["late_p"] for m in rs])
            print(f"{name:25s} {lp:7.2f} {np.mean([m['n'] for m in rs]):7.1f} "
                  f"{sc[0]:6.0f}/{sc[1]:.0f}/{sc[2]:.0f}/{sc[3]:.0f}".ljust(55)
                  + f"{bs[0]:5.0f}/{bs[1]:.0f}/{bs[2]:.0f}".ljust(20)
                  + f"{100 * np.mean(best >= 12):7.0f}% {100 * np.mean(best >= 20):4.0f}% {100 * np.mean(best >= 30):4.0f}%")


if __name__ == "__main__":
    if len(sys.argv) > 1 and sys.argv[1] == "theory":
        theory(int(sys.argv[2]) if len(sys.argv) > 2 else 300)
        sys.exit()
    if len(sys.argv) > 1 and sys.argv[1] == "dials":
        dials(int(sys.argv[2]) if len(sys.argv) > 2 else 150)
        sys.exit()
    if len(sys.argv) > 1 and sys.argv[1] == "dist":
        distributions(int(sys.argv[2]) if len(sys.argv) > 2 else 100)
        sys.exit()
    users = int(sys.argv[1]) if len(sys.argv) > 1 else 60
    res = simulate(users)
    labels = [p[2] for p in PROFILES]
    names = list(SYSTEMS)
    def table(title, key, fmt):
        print(f"\n== {title} ==")
        print(f"{'system':24s}" + "".join(f"{l:>7s}" for l in labels))
        for n in names:
            print(f"{n:24s}" + "".join(fmt(res[(n, l)][key]).rjust(7) for l in labels))
    table("mean score (correct answers), runs 3-10", "later", lambda v: f"{v:.1f}")
    table("run-1 score", "r1", lambda v: f"{v:.1f}")
    table("run-2 score", "r2", lambda v: f"{v:.1f}")
    table("within-user CV of score, runs 3-10", "cv", lambda v: f"{v:.2f}")
    table("frac of answers in challenge zone (p .25-.85)", "fr", lambda v: f"{v:.2f}")
    table("frac comfy (p>.85)", "co", lambda v: f"{v:.2f}")
    table("frac hopeless (p<.25)", "ho", lambda v: f"{v:.2f}")
    table("best streak", "best", lambda v: f"{v:.1f}")
    table("max rank reached", "wall", lambda v: f"{v:.0f}")
    table("warmup overlap (Jaccard first 12 words, consecutive runs)", "ov", lambda v: f"{v:.2f}")
