"""Inspect AI example: three questions, graded by matching (an Inspect task, needs inspect-ai installed)."""
from inspect_ai import Task, task
from inspect_ai.dataset import Sample
from inspect_ai.scorer import includes, model_graded_qa
from inspect_ai.solver import generate, system_message


@task
def capitals():
    return Task(
        dataset=[
            Sample(input="What is the capital of Australia? One word.", target="Canberra"),
            Sample(input="What is the capital of Canada? One word.", target="Ottawa"),
            Sample(input="What is the capital of Brazil? One word.", target="Brasília"),
        ],
        solver=[system_message("Answer briefly."), generate()],
        scorer=includes(),
    )


@task
def explain():
    return Task(
        dataset=[Sample(input="Why do we have seasons on Earth?", target="Because Earth's axis is tilted (about 23.5 degrees), not because of its distance from the Sun.")],
        solver=[generate()],
        scorer=model_graded_qa(),
    )
