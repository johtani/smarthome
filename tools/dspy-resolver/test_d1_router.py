import json

import httpx
import pytest

from d1_router import select
from dspy_common.catalog import CommandEntry


@pytest.mark.parametrize("probability,recheck", [(0.49, True), (0.5, False), (1, False)])
def test_only_uncertain_none_requests_full_recheck(probability, recheck):
    def reply(request):
        assert request.url.path == "/v1/systemone"
        return httpx.Response(200, json={"answers": {"command": {
            "choice": "none", "probabilities": {"none": probability},
        }}})

    with httpx.Client(base_url="http://test/v1", transport=httpx.MockTransport(reply)) as client:
        result = select(client, "d1", "openai/qwen", "sample", [CommandEntry("light on", "turn on")])
    assert (result is None) == recheck
    if not recheck:
        assert result.selected_command == result.selected_args == ""


@pytest.mark.parametrize("intent,target,expected", [
    ("opinion", 1, ("", "")),
    ("request", 0.5, ("start music", "")),
    ("request", 0.51, ("search and play", "Example Band Demo")),
])
def test_music_routing_and_split_args(intent, target, expected):
    def reply(request):
        if request.url.path == "/v1/systemone":
            return httpx.Response(200, json={"answers": {
                "command": {"choice": "c00"}, "intent": {"choice": intent}, "target": {"noul": target},
            }})
        assert request.url.path == "/v1/chat/completions" and expected[0] == "search and play"
        assert json.loads(request.content)["model"] == "qwen"
        values = {"artist": "Example Band", "title": "Demo", "other": "Demo"}
        return httpx.Response(200, json={"choices": [{"message": {"content": json.dumps(values)}}]})

    entries = [CommandEntry("start music", "random"), CommandEntry("search and play", "search", "keyword")]
    with httpx.Client(base_url="http://test/v1", transport=httpx.MockTransport(reply)) as client:
        result = select(client, "d1", "openai/qwen", "sample", entries)
    assert (result.selected_command, result.selected_args) == expected
