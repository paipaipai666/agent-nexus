from hypothesis import given, settings
from hypothesis import strategies as st

from agentnexus.agents.prompt_builder import assemble_react_messages, build_react_sections


@given(
    st.dictionaries(
        st.sampled_from([
            "memory_context", "conversation_context", "available_skill_context",
            "mcp_context", "project_instructions", "append_system_prompt",
            "todo_context", "environment_context",
        ]),
        st.uuids().map(lambda value: f"section-{value}"),
        max_size=8,
    ),
    st.text(max_size=40),
)
@settings(max_examples=150)
def test_nonempty_sections_appear_once_and_source_locations_resolve(sections_input, question):
    sections = build_react_sections(**sections_input)
    locations = {}
    messages = assemble_react_messages(
        system_rules="rules",
        tools_desc="tools",
        sections=sections,
        question=question,
        include_tools_desc=False,
        source_locations=locations,
    )
    rendered = [message["content"] for message in messages]
    for group, text in sections.items():
        assert sum(text in content for content in rendered) == 1, group
    for group in ("memory", "conversation"):
        if group in sections:
            index, text = locations[group]
            assert messages[index]["content"] == text
    assert messages[-1]["role"] == "user"
    assert messages[-1]["content"].endswith(question)

@given(st.text(min_size=1, max_size=100), st.text(min_size=1, max_size=100))
@settings(max_examples=100)
def test_project_and_append_prompts_are_preserved(project, appendix):
    sections = build_react_sections(project_instructions=project, append_system_prompt=appendix)
    rendered = "\n\n".join(
        message["content"]
        for message in assemble_react_messages(
            system_rules="rules",
            tools_desc="",
            sections=sections,
            question="q",
            include_tools_desc=False,
        )
    )
    assert project in rendered
    assert appendix in rendered
