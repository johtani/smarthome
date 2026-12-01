"""Route command selection through llama-swap's System One endpoint."""

import json

import dspy
import httpx

from dspy_common.catalog import CommandEntry


HINTS = {
    "start switch": "「スプラやるぞ」のように、スプラを今から遊ぶ意思を示した場合も start switch を選ぶ。引数は空。",
    "start ps5": "「プレステで遊ぶ」のように、プレステで今から遊ぶ意思を示した場合も start ps5 を選ぶ。引数は空。",
    "start meeting": "これから会議・ミーティングに入る宣言。開始を省略した短い宣言も含む。",
    "finish meeting": "会議・ミーティングが終わった、または終了するという明示的な宣言。",
}
INTENT = {
    "type": "choice",
    "instructions": "日本語の表現を三分類します。「～が聴けたらうれしい」「～が聴けるとうれしい」は再生の希望です。「～っていいよね」「～はお気に入り」は感想です。習慣や繰り返し聴いた感想を語る場合も感想です。否定の依頼や、今は見送って別の機会に延期する提案は拒否です。発話はどの分類ですか？",
    "criteria": {"request": "聴きたい・聴けたらうれしい・聴けるとうれしい・流して・お願いします", "opinion": "好き・お気に入り・いいよね・何度聴いても良いという感想", "decline": "かけないで・流さないで・不要・また今度にしよう・延期"},
}
TARGET = {
    "type": "noul",
    "instructions": "発話に、音楽の対象を特定するアーティスト名・曲名・アルバム名・ジャンル名が明示されていますか？ ジャズやテクノなどジャンルの名前が出ていれば曲名がなくても「はい」です。再生依頼かどうかとは独立に判定してください。",
}


def description(entry: CommandEntry) -> str:
    if entry.name == "switchbot device list":
        return "「SwitchBot の登録機器を一覧表示して」のように、SwitchBot と一覧表示の両方を明示した命令だけに一致する。"
    return (entry.description + " " + HINTS.get(entry.name, "")).strip()


def extract_args(client, model, text, entry):
    if entry.name == "search and play":
        prompt = '再生対象を原文から抽出し JSON を返してください。キー artist はアーティスト名、title は曲名、other はアルバム名・プレイリスト名・ジャンル・その他の検索対象。分からない欄は空文字。原文にない内容や指示語を加えないこと。複数欄が同じ対象を重複して含まないようにする。'
        fields = ("artist", "title", "other")
    else:
        prompt = f'選択済みコマンドは {entry.name}。引数仕様 {entry.args_text} に従い、発話に明示された引数だけを {{"args":"引数"}} のJSONで返す。対象なしなら空文字。'
        fields = ("args",)
    response = client.post("chat/completions", json={
        "model": model.removeprefix("openai/"),
        "messages": [{"role": "system", "content": prompt}, {"role": "user", "content": text}],
        "temperature": 0, "max_tokens": 256, "chat_template_kwargs": {"enable_thinking": False},
        "response_format": {"type": "json_object"},
    })
    response.raise_for_status()
    content = response.json()["choices"][0]["message"]["content"]
    values = json.loads(content.strip().removeprefix("</think>").strip())
    parts = [values[field].strip() for field in fields]
    return " ".join(dict.fromkeys(part for part in parts if part))


def score(value):
    if type(value) not in (float, int) or not 0 <= value <= 1:
        raise ValueError("invalid d1 score")
    return value


def select(client: httpx.Client, d1_model, qwen_model, text, entries):
    """Return None only when Qwen should re-evaluate the whole request."""
    choices = {f"c{i:02}": entry for i, entry in enumerate(entries)}
    criteria = {key: f"{entry.name} — {description(entry)}" for key, entry in choices.items()}
    criteria["none"] = "該当なし。カタログ外の操作、操作を依頼していない発話。"
    questions = {
        "command": {"type": "choice", "instructions": "発話が求めるスマートホームの操作を選ぶ。質問はその情報に対応するコマンドがある場合のみ選ぶ。どれにも該当しない場合は none。", "criteria": criteria},
        "intent": INTENT,
        "target": TARGET,
    }
    response = client.post("systemone", json={"model": d1_model, "state": text, "questions": questions})
    response.raise_for_status()
    answers = response.json()["answers"]
    command = answers["command"]
    choice = command["choice"]
    entry = None
    if choice == "none":
        if score(command["probabilities"]["none"]) < 0.50:
            return None
    else:
        entry = choices[choice]
        if entry.name in ("start music", "search and play"):
            entry = None
            if answers["intent"]["choice"] == "request":
                name = "search and play" if score(answers["target"]["noul"]) > 0.50 else "start music"
                entry = next((item for item in entries if item.name == name), None)
    args = ""
    route = "d1"
    if entry and entry.args_text and entry.name != "start music":
        args = extract_args(client, qwen_model, text, entry)
        route = "d1+qwen-args"
    return dspy.Prediction(selected_command=entry.name if entry else "", selected_args=args, rationale=route)
