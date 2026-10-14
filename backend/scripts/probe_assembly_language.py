#!/usr/bin/env python3
"""Opt-in AssemblyAI language-detection probe; incurs API charges.

Requires macOS `say`, ffmpeg, and ASSEMBLYAI_API_KEY in backend/.env.
Generated audio stays in a temporary directory. The report contains labels,
confidence scores, and durations, but no audio, text, or signed URLs.
"""

import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import urllib.request
import wave


API = "https://api.assemblyai.com/v2"
LANGUAGES = ("es", "en", "fr", "de", "it")
VOICES = {"es": "Mónica", "en": "Samantha", "fr": "Jacques", "de": "Anna", "it": "Alice"}
PASSAGES = {
    "es": (
        "Cada mañana, Clara abre la pequeña tienda de su barrio. Saluda a los vecinos, "
        "prepara café y coloca flores frescas junto a la ventana. Cuando termina su trabajo, "
        "camina por el parque y cuenta a sus amigos lo que ocurrió durante el día.",
        "Clara compra flores en la plaza y conversa con sus vecinos.",
    ),
    "en": (
        "Every morning, Clara opens the small shop in her neighborhood. She greets the "
        "neighbors, prepares coffee, and places fresh flowers beside the window. When work "
        "is finished, she walks through the park and tells her friends about the day.",
        "Clara buys flowers in the square and talks with her neighbors.",
    ),
    "fr": (
        "Chaque matin, Clara ouvre la petite boutique de son quartier. Elle salue les "
        "voisins, prépare du café et pose des fleurs fraîches près de la fenêtre. Quand "
        "son travail est terminé, elle traverse le parc et raconte sa journée à ses amis.",
        "Clara achète des fleurs sur la place et parle avec ses voisins.",
    ),
    "de": (
        "Jeden Morgen öffnet Clara den kleinen Laden in ihrer Nachbarschaft. Sie begrüßt "
        "die Nachbarn, kocht Kaffee und stellt frische Blumen ans Fenster. Nach der Arbeit "
        "geht sie durch den Park und erzählt ihren Freunden von ihrem Tag.",
        "Clara kauft Blumen auf dem Platz und spricht mit ihren Nachbarn.",
    ),
    "it": (
        "Ogni mattina Clara apre il piccolo negozio nel suo quartiere. Saluta i vicini, "
        "prepara il caffè e mette dei fiori freschi vicino alla finestra. Quando finisce "
        "di lavorare, attraversa il parco e racconta agli amici com'è andata la giornata.",
        "Clara compra fiori in piazza e parla con i suoi vicini.",
    ),
}


def load_key():
    key = os.environ.get("ASSEMBLYAI_API_KEY", "")
    if key:
        return key
    env_file = Path(__file__).resolve().parents[1] / ".env"
    for line in env_file.read_text().splitlines():
        if line.startswith("ASSEMBLYAI_API_KEY="):
            return line.partition("=")[2].strip().strip('"')
    raise RuntimeError("ASSEMBLYAI_API_KEY is missing")


def request_json(method, path, key, body=None, content_type="application/json"):
    headers = {"Authorization": key}
    if body is not None:
        headers["Content-Type"] = content_type
    request = urllib.request.Request(API + path, data=body, headers=headers, method=method)
    with urllib.request.urlopen(request, timeout=45) as response:
        return json.load(response)


def speak(root, language, text, number):
    aiff = root / f"segment-{number}.aiff"
    wav = root / f"segment-{number}.wav"
    subprocess.run(["say", "-v", VOICES[language], "-o", str(aiff), text], check=True)
    subprocess.run(
        ["ffmpeg", "-y", "-loglevel", "error", "-i", str(aiff), "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", str(wav)],
        check=True,
    )
    with wave.open(str(wav), "rb") as reader:
        assert reader.getparams().sampwidth == 2
        return reader.readframes(reader.getnframes())


def make_audio(root, name, segments):
    path = root / f"{name}.wav"
    duration_by_language = {}
    with wave.open(str(path), "wb") as writer:
        writer.setnchannels(1)
        writer.setsampwidth(2)
        writer.setframerate(16000)
        for number, (language, text) in enumerate(segments):
            frames = speak(root, language, text, f"{name}-{number}")
            writer.writeframes(frames)
            duration_by_language[language] = duration_by_language.get(language, 0) + len(frames) / 32000
    duration = sum(duration_by_language.values())
    dominant_language = max(duration_by_language, key=duration_by_language.get)
    dominant_share = max(duration_by_language.values()) / duration
    return path, round(duration, 1), dominant_language, round(dominant_share, 3)


def samples():
    cases = []
    for language in LANGUAGES:
        long, short = PASSAGES[language]
        cases.append((f"{language}_long", language, [(language, long)]))
        cases.append((f"{language}_short", language, [(language, short)]))
        if language != "en":
            cases.append((f"{language}_then_en", language, [(language, long), ("en", PASSAGES["en"][1])]))
            cases.append((f"en_then_{language}", "en", [("en", PASSAGES["en"][0]), (language, short)]))
            cases.append((f"{language}_en_alternating", language, [
                (language, short), ("en", PASSAGES["en"][1]), (language, short),
                ("en", PASSAGES["en"][1]), (language, short),
            ]))
            cases.append((f"en_{language}_alternating", "en", [
                ("en", PASSAGES["en"][1]), (language, short), ("en", PASSAGES["en"][1]),
                (language, short), ("en", PASSAGES["en"][1]),
            ]))
            cases.append((f"{language}_en_balanced", "ambiguous", [
                (language, short), ("en", PASSAGES["en"][1]),
                (language, short), ("en", PASSAGES["en"][1]),
            ]))
    return cases


def run_case(case, key, code_switching=False):
    name, expected, path, duration, dominant_share = case
    if isinstance(path, Path):
        with path.open("rb") as audio:
            upload = request_json("POST", "/upload", key, audio.read(), "application/octet-stream")
        audio_url = upload["upload_url"]
    else:
        audio_url = path
    body = json.dumps({
        "audio_url": audio_url,
        "speaker_labels": True,
        "speech_models": ["universal-3-5-pro"],
        "language_detection": True,
        "language_detection_options": {
            "expected_languages": list(LANGUAGES),
            "fallback_language": "auto",
            **({"code_switching": True} if code_switching else {}),
        },
    }).encode()
    started = request_json("POST", "/transcript", key, body)
    for _ in range(200):
        time.sleep(3)
        result = request_json("GET", "/transcript/" + started["id"], key)
        if result["status"] == "completed":
            return {
                "case": name, "expected": expected, "detected": result.get("language_code"),
                "confidence": result.get("language_confidence"), "duration_seconds": duration,
                "candidate_languages": (result.get("language_detection_results") or {}).get("code_switching_languages"),
                "dominant_share": dominant_share,
                "correct": result.get("language_code") == expected if expected != "mixed" else None,
            }
        if result["status"] == "error":
            return {"case": name, "expected": expected, "duration_seconds": duration, "error": "provider_error"}
    return {"case": name, "expected": expected, "duration_seconds": duration, "error": "poll timeout"}


def threshold_table(rows):
    valid = [row for row in rows if isinstance(row.get("confidence"), (int, float)) and row.get("correct") is not None]
    table = []
    for threshold in (0.5, 0.6, 0.7, 0.75, 0.8, 0.85, 0.9, 0.95):
        auto = [row for row in valid if row["confidence"] >= threshold]
        table.append({
            "threshold": threshold, "auto_accepted": len(auto),
            "wrong_auto_accepted": sum(not row["correct"] for row in auto),
            "would_prompt": len(valid) - len(auto),
        })
    return table


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=Path("/tmp/assembly-language-probe.json"))
    parser.add_argument("--jobs", type=int, default=3)
    parser.add_argument("--only", choices=("all", "alternating", "references"), default="all")
    parser.add_argument("--reference-json", type=Path, help="temporary JSON list of {case, expected, audio_url}; URLs are never written to the report")
    parser.add_argument("--cases", help="comma-separated case names to run")
    parser.add_argument("--code-switching", action="store_true", help="request ranked code-switching languages")
    args = parser.parse_args()
    key = load_key()
    with tempfile.TemporaryDirectory(prefix="assembly-language-probe-") as directory:
        root = Path(directory)
        cases = []
        if args.only != "references":
            for name, expected, segments in samples():
                if args.only == "alternating" and not ("alternating" in name or "balanced" in name):
                    continue
                if args.cases and name not in args.cases.split(","):
                    continue
                path, duration, dominant_language, dominant_share = make_audio(root, name, segments)
                # A near-even split has no useful single-language ground truth.
                expected = dominant_language if dominant_share >= 0.6 else "mixed"
                cases.append((name, expected, path, duration, dominant_share))
        if args.reference_json:
            for reference in json.loads(args.reference_json.read_text()):
                if args.cases and reference["case"] not in args.cases.split(","):
                    continue
                cases.append((reference["case"], reference["expected"], reference["audio_url"], None, None))
        print(f"Prepared {len(cases)} clips", flush=True)
        results = []
        with ThreadPoolExecutor(max_workers=args.jobs) as executor:
            futures = {executor.submit(run_case, case, key, args.code_switching): case[0] for case in cases}
            for future in as_completed(futures):
                name = futures[future]
                try:
                    row = future.result()
                except Exception as exc:
                    row = {"case": name, "error": type(exc).__name__}
                results.append(row)
                print(f"{name}: {row.get('detected', 'error')} @ {row.get('confidence', '-')}", flush=True)
    results.sort(key=lambda row: row["case"])
    report = {"model": "universal-3-5-pro", "expected_languages": LANGUAGES, "fallback_language": "auto", "code_switching": args.code_switching, "results": results, "thresholds": threshold_table(results)}
    args.output.write_text(json.dumps(report, indent=2) + "\n")
    print(f"Report: {args.output}")


if __name__ == "__main__":
    main()
