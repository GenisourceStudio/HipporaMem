# Memory-R1：通过强化学习增强大语言模型智能体管理和利用记忆的能力

> **原文**：*Memory-R1: Enhancing Large Language Model Agents to Manage and Utilize Memories via Reinforcement Learning*
> **arXiv**：2508.19828v5 [cs.CL]，2026 年 1 月 14 日
> **原文链接**：https://arxiv.org/abs/2508.19828
> **说明**：本文为中文全译版。公式、表格数据、模型名、基准名与引文年份均按原文保留；参考文献保留英文原题。

---

**作者：** Sikuan Yan*1,2、Xiufeng Yang*3、Zuchao Huang1、Ercong Nie1,2、Zifeng Ding2,4、Zonggen Li5、Xiaowen Ma1、Jinhe Bi1、Kristian Kersting6、Jeff Z. Pan7、Hinrich Schuetze1,2、Volker Tresp1,2、Yunpu Ma†1,2

**单位：**
1 慕尼黑大学（Ludwig Maximilian University of Munich）
2 慕尼黑机器学习中心（Munich Center for Machine Learning）
3 慕尼黑工业大学（Technical University of Munich）
4 剑桥大学（University of Cambridge）
5 香港大学（University of Hong Kong）
6 达姆施塔特工业大学（Technical University of Darmstadt）
7 爱丁堡大学（University of Edinburgh）

**邮箱：** s.yan@campus.lmu.de、cognitive.yunpu@gmail.com

## 摘要

大语言模型（LLM）在广泛的自然语言处理（NLP）任务中展现出令人瞩目的能力，但它们从根本上仍是*无状态的*（stateless），受限于有限的上下文窗口，这阻碍了长程推理。近期为解决这一局限的工作往往通过外部记忆库来增强大语言模型，然而现有的大多数流程都是静态且由启发式驱动的，缺乏一种学习得到的机制来决定存储、更新或检索什么。我们提出 Memory-R1，这是一个强化学习（RL）框架，通过两个专门化的智能体使大语言模型具备主动管理和利用外部记忆的能力：一个*记忆管理器（Memory Manager）*，学习结构化操作，包括 ADD、UPDATE、DELETE 和 NOOP；以及一个*回答智能体（Answer Agent）*，预先筛选相关条目并对其进行推理。两个智能体均通过结果驱动的强化学习（PPO 和 GRPO）进行微调，从而以极少的监督实现自适应的记忆管理。仅用 152 组训练问答对，Memory-R1 就超越了强基线，并在多种问题类型、三个基准测试（LoCoMo、MSC、LongMemEval）以及多个模型规模（3B–14B）上表现出良好的泛化能力。

**图 1：Memory-R1 与普通大语言模型记忆系统的对比。（左）在多会话对话中，用户在不同会话中提到收养了两只狗。（中）普通的记忆管理器（Memory Manager）将此误解为矛盾，发出 DELETE+ADD，导致记忆碎片化。（右）经过强化学习训练的记忆管理器（Memory Manager）发出单次 UPDATE 来整合该事实，而回答智能体（Answer Agent）将检索到的 60 条记忆蒸馏为相关的一条（"Andrew 收养了两只名为 Buddy 和 Scout 的狗"），并正确回答"2 只狗"。**

![图 1](Memory-R1_images/figure1_usecase.png)

## 1 引言

大语言模型（LLM）在理解和生成自然语言方面展现出卓越的能力，使其成为近期人工智能进展的核心（OpenAI 等, 2024；Qwen 等, 2025）。然而，它们从根本上仍是*无状态的*（Yu 等, 2025；Fan 等, 2025；Goodyear 等, 2025）：其记忆受限于有限的上下文窗口，任何落在此窗口之外的信息都会被遗忘，使它们无法在长对话或不断演化的任务中保持知识（Wang 等, 2024；Fei 等, 2023）。

一项早期的努力是 Tensor Brain 框架，它使用带有索引层和表征层的双层张量网络来建模情景记忆、语义记忆和工作记忆（Tresp 等, 2023）。近期的研究通过显式的外部记忆模块来增强大语言模型（Zhang 等, 2024），其中大多数采用检索增强生成（RAG）范式（Pan 等, 2025；Salama 等, 2025），将检索到的记忆条目附加到模型的输入提示中。虽然这扩展了对过去信息的访问，但也带来了一个根本性的检索挑战：启发式方法可能返回过少的条目，遗漏关键上下文，或返回过多条目，用无关信息淹没模型并降低性能（Liu 等, 2023）。在这一范式中，检索到的记忆未经有意义的过滤或优先级排序便被传递给大语言模型，迫使模型同时对相关和无关内容进行推理，使其容易受到噪声的干扰。相比之下，人类会广泛检索，但随后进行过滤，只整合最有用的部分，以维持连贯且不断演化的知识。

同样重要的是*记忆管理*（memory management）的挑战：决定记住、更新或丢弃什么。一些系统（Packer 等, 2023；Modarressi 等, 2024；Xiong 等, 2025）采用 CRUD 风格的操作，即创建、读取、更新和删除，这些操作改编自数据库（Martin 等, 1983）。一项更近期的工作（AIOS 等, 2024）通过搜索操作符扩展了这一范式，而 Mem0（Chhikara 等, 2025）则研究了操作符集合 {ADD, UPDATE, DELETE, NOOP}。我们采用这一设定，因为它为建模记忆动态提供了一个最小但富有表达力的框架。现有方法主要依赖普通大语言模型从上下文内（in-context）指令中选择操作，而没有任何与正确性相关的学习信号（Packer 等, 2023；Chhikara 等, 2025）。即使是简单的案例也可能失败。图 1 是从一段 LoCoMo 对话（Maharana 等, 2024）中抽取的简化示例，展示了用户如何说*"我收养了一只名叫 Buddy 的狗"*，随后又补充*"我又收养了一只名叫 Scout 的狗"*。普通系统将此误解为矛盾，发出 DELETE+ADD 并覆盖原有记忆。而经过训练的智能体则用 UPDATE 加以整合：*"Andrew 收养了两只狗，Buddy 和 Scout。"* 附录 A.1 提供了一段真实的对话轨迹，展示了该案例在实践中的情况。

这些检索和管理记忆的挑战在很大程度上仍未得到解决。监督式微调提供的帮助有限，因为为每一个记忆操作或检索决策打标签是不切实际的。相比之下，强化学习（RL）近期在将大语言模型行为与高层目标对齐方面显示出巨大潜力，包括工具使用（Qian 等, 2025；Wang 等, 2025）、网页导航（Wei 等, 2025）和搜索优化（Jin 等, 2025；Song 等, 2025）。基于这一成功，我们认为强化学习是大语言模型智能体实现自适应记忆所缺失的关键要素。通过优化基于结果的奖励，模型可以学习何时添加、更新、删除或保留信息，以及如何利用检索到的记忆进行推理。

在本文中，我们提出 Memory-R1，这是一个经过强化学习微调、记忆增强的大语言模型框架，包含两个专门化的智能体：（1）*记忆管理器（Memory Manager）*，执行结构化记忆操作以维护和演化记忆库；（2）*回答智能体（Answer Agent）*，应用*记忆蒸馏（Memory Distillation）*策略来过滤通过检索增强生成（Retrieval‑Augmented Generation，RAG）检索到的记忆，并对所选条目进行推理以产生答案。两个智能体均使用 PPO（近端策略优化）（Schulman 等, 2017）或 GRPO（组相对策略优化）（Shao 等, 2024）进行微调，仅用少至 152 组问答对便取得了强劲性能。在 LoCoMo 基准测试（Maharana 等, 2024）上，Memory-R1 相较最具竞争力的基线 Mem0（Chhikara 等, 2025）取得了显著增益。使用 LLaMA-3.1-8B-Instruct 骨干模型时，Memory-R1-GRPO 在 F1 上取得 28% 的相对提升，在 BLEU-1 上取得 34% 的相对提升，在 LLM-as-a-Judge 上取得 30% 的相对提升。这些提升在 LoCoMo 上确立了新的当前最优水平（SOTA），并凸显了 Memory-R1 以极少监督获得巨大性能增益的能力，彰显了其高效性。

我们的贡献总结如下：（1）我们提出 Memory-R1，这是首个面向记忆增强大语言模型的强化学习框架，由一个执行结构化记忆操作的*记忆管理器（Memory Manager）*和一个对通过 RAG 检索到的记忆进行过滤与推理的*回答智能体（Answer Agent）*组成。（2）我们开发了一种使用 PPO 和 GRPO 的数据高效微调策略，使 Memory-R1 仅用少至 152 组问答对便能取得强劲性能，表明在极少监督下也能实现显著的记忆能力提升。（3）我们对强化学习的选择、模型规模和记忆设计进行了深入分析，为构建下一代具备记忆感知和推理能力的大语言模型智能体提供了可操作的洞见。

## 2 相关工作

### 2.1 记忆增强的基于大语言模型的智能体

大语言模型已成为强大的通用推理器，能够进行多轮对话、将任务分解为可执行的步骤，并利用先前的上下文来指导决策（Brown 等, 2020；Chowdhery 等, 2022；OpenAI 等, 2024）。然而，它们对固定长度上下文窗口的依赖限制了其在长时间交互中保留信息的能力。为克服这一点，近期的工作通过外部记忆模块增强大语言模型智能体，通过有选择地存储、检索和更新信息，实现长程推理和持续的知识积累。若干方法体现了这一趋势。LoCoMo（Maharana 等, 2024）引入了一个基准测试，用于评估智能体检索和推理时间上久远的对话历史的能力。ReadAgent（Lee 等, 2024）提出了一种受人类启发的阅读智能体，使用基于要点的记忆对极长上下文进行推理。

MemoryBank（Zhong 等, 2024）提出了一种用于终身智能体记忆的组合式记忆控制器。MemGPT（Packer 等, 2023）引入了带有调度策略的工作缓冲区和长期缓冲区。为获得更广阔的视角，我们建议读者参阅近期关于人工智能智能体记忆系统的综述（Du 等, 2025）。虽然现有大多数方法依赖静态的记忆设计，但我们的工作则开发了一种通过强化学习训练的可学习记忆系统。

### 2.2 大语言模型与强化学习

随着研究者寻求超越静态的监督式微调，使模型能够从动态的交互式反馈中学习，大语言模型与强化学习的交叉领域受到越来越多的关注。基于人类反馈的强化学习（RLHF）（Ouyang 等, 2022）是一种用于将大语言模型输出与人类偏好对齐的基础方法。近期的工作将强化学习扩展到面向大语言模型的更结构化的决策任务。例如，Toolformer（Schick 等, 2023）和 ReAct 风格的智能体（Yao 等, 2023）将工具使用构建为一个强化学习问题，其中大语言模型学习何时查询外部工具或 API。Search-R1（Jin 等, 2025）使用强化学习训练大语言模型发出网络搜索查询，以最大化最终答案的正确性。类似地，试错方法（Trial and Error）（Song 等, 2024）优化智能体以选择更好的推理路径。这些方法表明强化学习能够改进大语言模型中的复杂行为序列。然而，大语言模型中的记忆管理和利用在强化学习设定下仍未得到充分探索。现有的记忆增强大语言模型系统（Chhikara 等, 2025；Packer 等, 2023）通常依赖启发式方法来控制记忆操作，缺乏适应性和长期优化。我们的工作 Memory-R1 是首批将记忆操作选择以及相关记忆的利用构建为强化学习问题的工作之一。

**图 2：Memory-R1 框架概览。阶段 1（蓝色）通过经强化学习微调的记忆管理器（Memory Manager）构建并更新记忆库，该管理器为每个新的对话轮次选择操作 {ADD, UPDATE, DELETE, NOOP}。阶段 2（绿色）通过回答智能体（Answer Agent）回答用户问题，该智能体应用记忆蒸馏（Memory Distillation）策略对检索到的记忆进行推理。**

![图 2](Memory-R1_images/figure2_pipeline.png)

---

## 3 方法

我们提出 Memory-R1，这是一个面向多会话对话任务的强化学习（RL）框架。在这一框架中，每个对话包含多个*会话*（session）（即发生在不同时间的独立交互），而每个会话由若干*轮次*（turn）组成（即两个用户之间的一次来回交流）。回答问题始终需要综合分散在各个会话中的信息，这给长程（long-horizon）记忆管理与推理带来了巨大挑战。图 2 展示了整体流程。在每一轮对话中，大语言模型（LLM）提取并总结值得记忆的信息，然后作为检索增强生成（RAG）框架的一部分，从记忆库中检索相关条目。*记忆管理器（Memory Manager）*决定执行 `ADD`、`UPDATE`、`DELETE` 或 `NOOP`，从而维护并演化记忆状态。在问答环节，*回答智能体（Answer Agent）*对检索到的记忆应用记忆蒸馏（Memory Distillation）策略，以过滤噪声，并针对最相关的内容进行推理。两个智能体均使用 PPO（近端策略优化）或 GRPO（组相对策略优化）进行微调，从而实现对记忆操作和选择性利用的、以结果为导向的学习。更多实现细节（如模型超参数、优化调度和训练设置）见附录 D。

### 面向记忆管理器的 RL 微调

#### 任务定义

*记忆管理器（Memory Manager）*通过为从对话中提取的每一条新信息选择 `ADD`、`UPDATE`、`DELETE`、`NOOP` 之一来维护记忆库，并同时输出操作及更新后的内容 $m'$。训练使用：（i）一个部分构建的记忆库，以及（ii）一个包含与下游问答相关信息的新对话轮次。目标是学习哪种操作能够产生使回答智能体正确作答的记忆状态。形式上，记忆管理器被建模为一个策略 $\pi_\theta$，它以提取的信息 $x$ 和检索到的记忆 $\mathcal{M}_{\text{old}}$ 作为输入，并输出一个操作 $o$ 及内容 $m'$：

$$
(o, m') \sim \pi\theta(\cdot \mid x, \mathcal{M}_{\text{old}}),
$$

其中，$x$ 是新信息，$\mathcal{M}_{\text{old}}$ 是当前记忆库。数据构建细节见附录 B。

#### 面向记忆管理器的 PPO

我们使用*近端策略优化*（PPO；Schulman 等, 2017）对记忆管理器进行微调。给定候选记忆 $x$ 和记忆库 $\mathcal{M}_{\text{old}}$，管理器从策略 $\pi_\theta$ 中采样一个操作 $o$ 和更新后的内容 $m'$，将其应用于记忆库，并把结果传给冻结的回答智能体。答案的正确性提供一个标量奖励 $r$，我们据此估计一个优势 $A$。裁剪后的 PPO 目标函数为：

$$
\mathcal{J}(\theta) =
\mathbb{E} \left[
\min\big( \rho_\theta A,\;
\text{clip}(\rho_\theta, 1-\epsilon, 1+\epsilon) A \big)
\right],
$$

其中，$\rho_\theta = \frac{\pi_\theta(o, m' \mid x, \mathcal{M}_{\text{old}})}{\pi_{\text{old}}(o, m' \mid x, \mathcal{M}_{\text{old}})}$ 是重要性比率，$A$ 是基于答案的奖励 $r$ 估计得到的优势，$\epsilon$ 是用于稳定更新的裁剪阈值。

#### 面向记忆管理器的 GRPO

我们还使用*组相对策略优化*（GRPO；Shao 等, 2024）训练记忆管理器，该方法针对每个状态采样一组包含 $G$ 个候选动作，并计算它们的相对优势。这一形式避免了显式价值函数，同时保持了 PPO 式的稳定性。对于状态 $s=(x,\mathcal{M}_{\text{old}})$，GRPO 的目标函数为：

$$
\mathcal{J}(\theta) = 
\mathbb{E} \Bigg[ 
\frac{1}{G} \sum_{i=1}^G 
\rho_\theta^{(i)} A_i
- \beta \, \mathbb{D}_{\text{KL}} \!\left[ \pi_\theta \,\|\, \pi_{\text{ref}} \right]
\Bigg],
$$

其中，每个候选 $i$ 产生奖励 $r_i$；$A_i = \frac{r_i - \text{mean}(\mathbf{r})}{\text{std}(\mathbf{r})}, \quad \mathbf{r} = {r_1,\ldots,r_G},$ 是其标准化的组相对优势，$\rho_\theta^{(i)}$ 是每个动作的重要性比率。KL（散度）项对更新进行正则化，以防止策略偏离参考策略 $\pi_{\text{ref}}$。

#### 记忆管理器的奖励设计

我们采用以结果为导向的奖励：记忆管理器的操作根据其下游问答效果来评判。在应用操作 $o$ 及所提议的内容 $m'$ 之后，更新后的记忆库被传给冻结的回答智能体，奖励则基于答案的正确性：

$$
R_{answer} = \mathrm{EM}(y_{\text{pred}}, y_{\text{gold}})
$$

其中，$y_{\text{pred}}$ 是预测答案，$y_{\text{gold}}$ 是真实答案。这一精确匹配（EM）信号无需人工标注，具备可扩展性，并且足以教会模型有效的记忆操作。

### 面向回答智能体的 RL 微调

#### 任务定义

回答智能体利用记忆管理器维护的记忆库来回答多会话对话中的问题。遵循（Chhikara 等, 2025）的做法，每个问题通过基于相似度的 RAG 检索出 60 个候选记忆，智能体在生成答案前执行*记忆蒸馏（Memory Distillation）*，以选出最相关的条目。

我们将该智能体建模为一个策略 $\pi_\theta$，它将问题 $q$ 和检索集合 $\mathcal{M}_{\text{ret}}$ 映射为答案 $y$：

$$
y \sim \pi_\theta(\cdot \mid q, \mathcal{M}_{\text{ret}}).
$$

#### 面向回答智能体的 PPO

我们使用与第 3.1 节相同的 PPO 算法对回答智能体进行微调。智能体接收问题 $q$ 和检索到的记忆 $\mathcal{M}_{\text{ret}}$，并生成答案 $y$。其目标函数与式（2）相同，只是应用于生成的序列。重要性比率为：

$$
\rho_{\theta}(q, \mathcal{M}_{\text{ret}}) =
\frac{\pi_{\theta}(y \mid q, \mathcal{M}_{\text{ret}})}
{\pi_{\text{old}}(y \mid q, \mathcal{M}_{\text{ret}})} ,
$$

其中，$y$ 是生成的答案。优势来自最终答案的质量（例如精确匹配（EM）），裁剪则确保更新稳定。

#### 面向回答智能体的 GRPO

我们还按照第 3.1 节中的形式，使用 GRPO 对回答智能体进行微调。对于每个 $(q, \mathcal{M}_{\text{ret}})$，策略采样 $G$ 个候选答案 ${y_i}_{i=1}^G$。它们相对于 $y_{\text{gt}}$ 的精确匹配（EM）奖励被归一化为组相对优势。GRPO 使用与 PPO 相同的重要性比率（按候选逐个计算），并通过在每组内比较候选答案，在无需价值函数的情况下稳定训练。

#### 回答智能体的奖励设计

我们使用生成答案 $y_{\text{pred}}$ 与真实答案 $y_{\text{gold}}$ 之间的精确匹配（EM）分数作为奖励。这一设计将奖励与最终答案的正确性直接挂钩，鼓励智能体以产生准确输出的方式选择和推理记忆，而非针对中间步骤进行优化。

| 模型 | 方法 | Single Hop F1↑ | Single Hop B1↑ | Single Hop J↑ | Multi-Hop F1↑ | Multi-Hop B1↑ | Multi-Hop J↑ | Open Domain F1↑ | Open Domain B1↑ | Open Domain J↑ | Temporal F1↑ | Temporal B1↑ | Temporal J↑ | Overall F1↑ | Overall B1↑ | Overall J↑ |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| LLaMA-3.1-8B-Instruct | LoCoMo (RAG) | 12.25 | 9.77 | 13.81 | 13.69 | 10.96 | 20.48 | 11.59 | 8.30 | 15.96 | 9.38 | 8.15 | 4.65 | 11.41 | 8.71 | 13.62 |
| LLaMA-3.1-8B-Instruct | A-Mem | 21.62 | 16.93 | 44.76 | 13.82 | 11.45 | 34.93 | 34.67 | 29.13 | 49.38 | 25.77 | 22.14 | 36.43 | 29.20 | 24.40 | 44.76 |
| LLaMA-3.1-8B-Instruct | Mem0 | 27.29 | 18.63 | 43.93 | 18.59 | 13.86 | 37.35 | 34.03 | 24.77 | 52.27 | 26.90 | 21.06 | 31.40 | 30.41 | 22.22 | 45.68 |
| LLaMA-3.1-8B-Instruct | MemoryOS | 31.89 | 23.05 | 52.72 | 13.80 | 12.78 | 31.33 | 40.74 | 33.67 | 57.36 | 28.74 | 21.44 | 23.64 | 35.04 | 27.99 | 48.20 |
| LLaMA-3.1-8B-Instruct | Memory-SFT | 34.64 | 23.73 | 56.90 | 20.80 | 16.26 | 37.35 | 46.47 | 37.35 | 63.27 | 47.18 | 34.58 | **54.65** | 42.81 | 32.98 | 58.76 |
| LLaMA-3.1-8B-Instruct | Memory-R1-PPO | 32.52 | 24.47 | 53.56 | 26.86 | 23.47 | 42.17 | 45.30 | 39.18 | 64.10 | 41.57 | 26.11 | 47.67 | 41.05 | 32.91 | 57.54 |
| LLaMA-3.1-8B-Instruct | Memory-R1-GRPO | **35.73** | **27.70** | **59.83** | **35.65** | **30.77** | **53.01** | **47.42** | **41.24** | **68.78** | **49.86** | **38.27** | 51.55 | **45.02** | **37.51** | **62.74** |
| Qwen-2.5-7B-Instruct | LoCoMo (RAG) | 9.57 | 7.00 | 15.06 | 11.84 | 10.02 | 19.28 | 8.67 | 6.52 | 12.79 | 8.35 | 8.74 | 5.43 | 8.97 | 7.27 | 12.17 |
| Qwen-2.5-7B-Instruct | A-Mem | 18.96 | 12.86 | 40.78 | 14.73 | 12.66 | 31.32 | 30.58 | 26.14 | 46.90 | 23.67 | 20.67 | 28.68 | 26.08 | 21.78 | 40.78 |
| Qwen-2.5-7B-Instruct | Mem0 | 24.96 | 18.05 | 61.92 | 20.31 | 15.82 | 48.19 | 32.74 | 25.27 | 65.20 | 33.16 | 26.28 | 38.76 | 30.61 | 23.55 | 53.30 |
| Qwen-2.5-7B-Instruct | MemoryOS | 29.55 | 22.59 | 48.12 | 21.03 | 18.41 | 38.55 | 40.85 | 36.26 | 63.14 | 26.26 | 19.70 | 24.81 | 34.64 | 29.36 | 51.26 |
| Qwen-2.5-7B-Instruct | Memory-SFT | 27.81 | 20.25 | 57.74 | 24.62 | 22.28 | 46.99 | 43.33 | 34.06 | 66.85 | 44.41 | 34.32 | **52.71** | 39.51 | 30.84 | 61.13 |
| Qwen-2.5-7B-Instruct | Memory-R1-PPO | **34.22** | 23.61 | 57.74 | **32.87** | **29.48** | **53.01** | 44.78 | 38.72 | 66.99 | 42.88 | 30.30 | 42.25 | 41.72 | 33.70 | 59.53 |
| Qwen-2.5-7B-Instruct | Memory-R1-GRPO | 33.64 | **26.06** | **62.34** | 23.55 | 20.71 | 40.96 | **46.86** | **40.92** | **67.81** | **47.75** | **38.49** | 49.61 | **43.14** | **36.44** | **61.51** |

**表 1：Memory-R1 与基线模型在 LoCoMo 基准数据集上、基于 LLaMA-3.1-8B-Instruct 和 Qwen-2.5-7B-Instruct 的评估结果。模型在 F1、BLEU-1（B1）和 LLM-as-a-Judge（J）指标上，针对*单跳（Single Hop）*、*多跳（Multi-Hop）*、*开放域（Open Domain）*和*时间（Temporal）*类问题进行评估。数值越高表示性能越好。最佳结果以粗体标出。**

---

## 实验

### 实验设置

#### 数据集与模型

我们在三个基准测试上评估 Memory-R1：LoCoMo（Maharana 等, 2024）、MSC（Packer 等, 2023）和 LongMemEval（Wu 等, 2024）。LoCoMo 包含长程多会话对话（约 600 轮、26k 个 token），其中的问答对涵盖单跳、多跳、开放域和时间推理。遵循先前工作（Chhikara 等, 2025），我们排除对抗性子集，并采用 1:1:8 的训练/验证/测试划分（152/81/1307 个问题）。模型仅在 LoCoMo 上训练，并在 MSC 和 LongMemEval 上进行零样本评估。我们使用 LLaMA-3.1-8B-Instruct 和 Qwen-2.5 Instruct 骨干模型（3B、7B、14B）。数据集构建细节见附录 B。

#### 评估指标

我们使用三个指标评估性能：token 级 F1（F1）、BLEU-1（B1）和 LLM-as-a-Judge（J）。F1 和 B1 衡量与真实答案的词法重叠度，而 J 使用一个独立的大语言模型（LLM）来评估语义正确性、相关性、完整性和上下文恰当性。LLM-as-a-Judge 的实现细节见附录 C。

#### 基线

为了评估 Memory-R1 的有效性，我们将其与多个用于多会话对话推理的既有基线进行比较：
（1）LoCoMo（Maharana 等, 2024），一种 RAG 式框架，将整个对话转换为分块并检索相关片段以回答问题，作为长程、多会话对话推理的基准基线；
（2）A‑Mem（Xu 等, 2025），一种动态的智能体记忆系统，创建、链接并更新结构化记忆，以增强跨会话推理；
（3）Mem0（Chhikara 等, 2025），一种模块化记忆系统，具有显式的上下文内（in-context）记忆操作，专为可扩展部署而设计；
（4）MemoryOS（Kang 等, 2025），一种系统级框架，将记忆视为大语言模型（LLM）的操作系统抽象，提供跨会话记忆读、写和管理的统一机制，以支持长程推理；
（5）Memory-SFT。为了隔离 RL 的作用，我们实现了本框架的一个监督微调变体。Memory-SFT 使用与 Memory-R1 相同的架构和训练数据，但用来自 GPT-5 生成轨迹的行为克隆取代了 RL 优化。

为了公平比较，我们使用 LLaMA‑3.1‑8B‑Instruct 和 Qwen‑2.5‑7B‑Instruct 两种模型作为骨干模型，重新实现了所有基线，温度设为 0，最大 token 限制为 2048。这一统一的设置确保了可复现性，并使我们能够评估每种方法在不同模型架构上的表现。

**图 3：Memory-R1 在不同模型规模（Qwen-2.5-3B、7B、14B-Instruct）上的可扩展性。经 PPO 和 GRPO 调优的变体在 F1、BLEU-1（B1）和 LLM-as-a-Judge（J）指标上均持续优于基础模型，展现出良好的规模扩展行为。**

![图 3](Memory-R1_images/qwen_models_line_charts_all_in_one.png)

**图 4：Memory-R1 在三个基准测试（LoCoMo、MSC 和 LongMemEval）上的泛化分析，分别使用 LLaMA-3.1-8B-Instruct（左）和 Qwen-2.5-7B-Instruct（右）作为骨干模型。**

![图 4](Memory-R1_images/three_dataset_radar_charts_comparison.png)

**图 5：Memory-R1 的消融实验分析。每个子图展示移除某一组件的影响：（a）记忆管理器（Memory Manager），（b）回答智能体（Answer Agent），（c）记忆蒸馏（Memory Distillation），（d）完整流程。所有消融实验中性能均下降，表明每个组件都有助于最终结果。灰色虚线表示未经 RL 微调的基线流程。**

![图 5](Memory-R1_images/ablation_study_comparison.png)

### 主要结果

表 1 报告了 Memory-R1 在 LoCoMo 基准测试上跨 LLaMA-3.1-8B-Instruct 和 Qwen-2.5-7B-Instruct 模型的性能，涵盖单跳、多跳、开放域和时间推理等多种问题类型。我们评估了 Memory-R1 的两个变体，一个用 PPO 微调，另一个用 GRPO 微调，并将它们与领先的记忆增强基线进行比较，包括 LoCoMo（RAG）、A-Mem、Mem0、MemoryOS 和 Memory-SFT。

在两个模型系列中，Memory-R1 持续取得新的当前最优水平（SOTA）性能。在 LLaMA-3.1-8B 上，Memory-R1-GRPO 实现了最强的整体性能，相对于最强基线 MemoryOS，F1 提升了 28.5%，B1 提升了 34.0%，J 提升了 30.2%。同样，Memory-R1-PPO 也带来了显著改进，整体 F1、B1 和 J 分数分别提升了 17.2%、17.6% 和 19.4%。当应用于 Qwen-2.5-7B-Instruct 时，Memory-R1-GRPO 再次成为最佳表现者，以 24.5%（F1）、24.1%（B1）和 20.0%（J）的优势超越 MemoryOS。PPO 仍然具有竞争力，相比所有非 RL 基线都取得了强劲增益。值得注意的是，尽管 Memory-SFT 受益于强大教师模型（GPT-5）的指导，我们的强化学习方法仍然优于它，凸显了结果驱动优化相对于纯监督模仿的有效性。

### 泛化与可扩展性

我们进一步研究了 Memory-R1 在不同模型规模和数据集上的鲁棒性。图 3 展示了 Qwen-2.5 系列（3B、7B、14B）上的结果。Memory-R1 在每种规模下都持续优于基础模型，PPO 和 GRPO 在 F1、BLEU-1 和 J 分数上均带来明显增益。这些改进随着模型规模扩大而持续存在，表明无论骨干模型容量如何，强化学习在教会大语言模型（LLM）进行记忆管理方面仍然有效。

为了评估跨任务泛化能力，我们将仅在 LoCoMo 上微调的流程直接应用于另外两个基准测试：MSC 和 LongMemEval。如图 4 所示，尽管从未在 MSC 或 LongMemEval 上训练过，采用 PPO 和 GRPO 的 Memory-R1 仍在三个数据集和各项指标上持续取得一致的改进。这种零样本迁移凸显了 Memory-R1 的鲁棒性，并展示了其超越训练分布进行泛化的能力。这些增益涵盖单跳、多跳、开放域和时间类问题，表明 Memory-R1 是一个可泛化的框架，适用于具备长程推理能力的自适应、记忆增强型大语言模型（LLM）。LoCoMo、MSC 和 LongMemEval 的详细结果及按类型的细分见附录 F。

### 消融实验

我们进行消融实验以评估 Memory-R1 中各组件的贡献，分别隔离记忆管理器（Memory Manager）、回答智能体（Answer Agent）和记忆蒸馏（Memory Distillation）机制的影响。我们还比较了 PPO 和 GRPO 的训练动态。

#### 记忆管理器的作用

我们将完整的 Memory-R1 流程与一个未对记忆管理器进行 RL 微调的消融变体进行比较，两者均使用 LLaMA-3.1-8B-Instruct。如图 5（a,d）所示，移除经 RL 微调的记忆管理器会持续降低性能。在 PPO 下，F1、BLEU-1 和 LLM-as-a-Judge 分别从 41.0、32.9 和 57.5 下降到 34.5、28.1 和 49.0。在 GRPO 下，相应分数下降到 37.5、30.6 和 52.9。这些结果证实，结果驱动的 RL 相比脚本化控制能够实现更有效的记忆操作。

#### 回答智能体的作用

图 5（b,d）表明，对回答智能体进行 RL 微调可显著提升答案质量。没有 Memory-R1 回答智能体时，PPO 的 F1、BLEU-1 和 J 分数分别为 32.5、24.6 和 59.4，而 GRPO 达到 33.0、24.9 和 59.9。使用完整流程时，PPO 提升至 41.0、32.9 和 57.5，GRPO 进一步提升到 45.0、37.5 和 62.7。这表明奖励驱动的微调能够超越静态检索提升答案质量。案例研究见附录 A.2。

#### 记忆蒸馏的作用

我们通过比较有无蒸馏训练的回答智能体来评估记忆蒸馏（图 5（c,d））。启用蒸馏后，PPO 在 F1、BLEU-1 和 J 上分别从 39.3、30.9 和 57.4 提升到 41.0、32.9 和 57.5。GRPO 表现出更大的增益，从 41.0、34.4 和 60.1 提升到 45.0、37.5 和 62.7。这些结果表明，过滤不相关的记忆可以减少噪声并改善推理。

#### 经 RL 微调的回答智能体在更强的记忆管理器下获得更大增益

我们测试了回答智能体的增益是否取决于记忆管理器的质量。图 6 比较了使用 LLaMA-3.1-8B 管理器的 PPO/GRPO 智能体与使用更强 GPT-4o-mini 管理器的情况。在更强的管理器下改进更大（F1：+10.10 对比 +19.72；BLEU-1：+10.81 对比 +18.19；J：+5.05 对比 +15.76），表明 Memory-R1 具有复合增益，且回答智能体随记忆质量而扩展。

**图 6：当与更强的记忆管理器配对时，回答智能体的性能增益增大，显示出更高记忆质量带来的复合收益。**

![图 6](Memory-R1_images/answer_agent_comparison.png)

#### RL 策略的比较

我们比较了 PPO 和 GRPO 用于训练回答智能体的效果，使用与真实答案的精确匹配（EM）作为奖励信号。如图 7 所示，GRPO 表现出更快的初始收敛，这可能归因于其分组回报归一化提供了更强的早期指导。然而，随着训练的进行，两种方法都稳步改进，最终达到相当的最终奖励水平。

#### 奖励设计分析

我们尝试了不同的奖励模型来微调回答智能体。如表 2 所示，将 LLM-as-a-Judge 的值用作奖励可获得最高的 J 分数（63.58），但在 F1 和 BLEU-1 上表现较差。这是因为该奖励鼓励更长、更具描述性的答案，与字符串重叠指标不一致。例如，当被问到"John 和 James 是否一起学习过？"时，基于 EM 的模型输出"是"，而基于 LLM-as-a-Judge 的模型则生成"是的，John 和 James 一起学习过，因为根据上面的记忆，他们是同一个在线编程小组的成员"。尽管两者在语义上都正确，但后者在 F1 和 BLEU-1 下会受到惩罚。这使得与基线进行直接比较变得困难，因为回答不再受长度控制。为避免依赖单一指标带来的偏差，我们采用 EM 奖励，它在三个指标上都产生了均衡的改进。

**表 2：奖励设计选择对比。采用基于 J 的奖励的 PPO 获得更高的 J 分数，但由于输出冗长，F1 和 B1 较低；而基于 EM 的奖励在各指标上取得均衡的表现。**

| 方法 | F1↑ | B1↑ | J↑ |
| --- | --- | --- | --- |
| PPO（基于 J 的奖励模型） | 33.69 | 23.36 | **63.58** |
| PPO（基于 EM 的奖励模型） | **41.05** | **32.91** | 57.54 |

**图 7：以精确匹配作为奖励时，PPO 和 GRPO 在回答智能体上的训练奖励曲线。GRPO 初始收敛更快，两者最终达到相似的奖励水平。**

![图 7](Memory-R1_images/compare_grpo_ppo.png)

#### 习得的记忆蒸馏与重排序的比较

我们从准确率和推理延迟两方面，在三种设置下比较了 Memory-R1 中习得的记忆蒸馏与基于重排序器的流程：Base、Base + Reranker，以及带有 GRPO 训练的回答智能体的 Memory-R1（图 8）。虽然重排序带来适度的准确率提升，但会产生显著的延迟开销。相比之下，Memory-R1 以更低的中位延迟和尾部延迟实现了更高的准确率，展现出更有利的准确率—延迟权衡。更多分析见附录 G。

**图 8：不同推理流程的准确率与延迟比较：Base、Base + Reranker 和 Memory-R1（GRPO）。**

![图 8](Memory-R1_images/acc_vs_latency.png)

## 结论

我们提出了 Memory-R1，这是一个强化学习框架，使基于大语言模型（LLM）的智能体能够有效管理和利用外部记忆。与启发式流程不同，Memory-R1 学习记忆操作以及用于回答的记忆蒸馏与使用。仅用 152 个训练样本，它就在 LoCoMo 上取得了当前最优水平（SOTA）的结果，能够跨模型规模扩展，并且无需重新训练即可泛化到 MSC 和 LongMemEval。消融实验证实，强化学习改进了系统的每个组件。总体而言，Memory-R1 凸显了强化学习是大语言模型（LLM）中自适应和智能体记忆的一个有前景的方向。

## Limitations（局限性）

我们的评估聚焦于以对话为中心的数据集。虽然这些基准测试涵盖广泛的推理类型，但将 Memory-R1 扩展到多模态数据可能带来超出本工作范围的挑战。此外，我们分别训练记忆管理器（Memory Manager）和回答智能体（Answer Agent），以确保在稀疏奖励下的稳定性。这种分离是必要的，但使流程不够直接。端到端的多智能体强化学习方法可以简化训练并实现更丰富的协调，我们将其视为未来工作的一个有前景的方向。

---

## 附录

## 附录 A 智能体微调前后的行为案例研究

### A.1 从上下文内（in-context）记忆管理器到强化学习（RL）微调的记忆管理器

为展示强化学习（RL）微调如何改进记忆操作，我们给出两个真实且具有代表性的例子。在第一个案例中，用户最初提到收养了一只名叫 Buddy 的狗，之后又表示他们收养了另一只名叫 Scout 的狗。

**对话片段：**

> • Audrey：真是个好消息！这只小狗叫什么名字？
> • Andrew：我们花了好一阵子才决定，但最后给小狗取名叫 'Scout'——这个名字似乎非常适合它爱冒险的精神。

**原始记忆管理器操作（失败）：**

> **执行的操作：**
> • DELETE："Andrew 从收容所收养了一只新狗并给它取名 Buddy，因为它是他的好伙伴。"
> • DELETE："Andrew 喜欢和他新收养的狗 Buddy 一起散步，以此共度美好时光并呼吸新鲜空气。"
> • ADD："Andrew 收养了一只新狗并给这只小狗取名 'Scout'，因为这个名字似乎非常适合它爱冒险的精神。"

**Memory-R1 记忆管理器操作（成功）：**

> **执行的操作：**
> • UPDATE："Andrew 从收容所收养了一只新狗并给它取名 Buddy，因为它是他的好伙伴。" -> "Andrew 从收容所收养了一只狗并给它取名 Buddy，因为它是他的好伙伴，后来又收养了另一只名叫 Scout 的狗。"

**讨论：**
基于大语言模型（LLM）的原始记忆管理器将第二次收养误解为矛盾，因为它看到了两条独立的陈述："收养了一只名叫 Buddy 的狗"和"又收养了另一只名叫 Scout 的狗"，并认为狗的名字不同就意味着新陈述取代了旧陈述。结果，它删除了第一只狗（"Buddy"）并添加了第二只狗（"Scout"），导致记忆碎片化且不准确。相比之下，经过强化学习（RL）微调的记忆管理器（Memory Manager）将这些事件识别为互补关系，并用一次 `UPDATE` 将它们合并，维护了连贯的记忆库，使系统能够正确回答。本案例说明了强化学习如何增强智能体理解 `ADD`、`UPDATE` 和 `DELETE` 之间细微差别的能力，使模型能够更智能地处理重叠或相关的信息。

为进一步展示强化学习（RL）微调如何改进记忆操作，我们再给出一个来自用户—智能体对话的真实案例，涉及 Joanna 对宠物的感受以及她的过敏情况，尤其是对乌龟的过敏。

**对话片段：**

> • Joanna：我真希望自己不过敏！如果可以的话，我今天就想养两只乌龟！我最近还发现自己也对蟑螂过敏，所以谁知道我到底能不能养宠物呢。
> • Nate：很遗憾！也许还有其他动物你可以考虑！不过在此期间，我一定会给你发我那些乌龟的照片，这样你既能看着它们长大，又不用靠得太近。

**原始记忆管理器操作（失败）：**

> **执行的操作：**
> • DELETE："Joanna 对大多数爬行动物和带毛的动物过敏，这会导致她的脸浮肿发痒。尽管如此，她还是找到了其他获得快乐的方式。"
> • DELETE："Joanna 觉得乌龟很平和，并认为它们能带来平静与喜悦。"
> • DELETE："Joanna 认为养宠物一定是一种美妙的体验。"
> • ADD："Joanna 对乌龟和蟑螂过敏，这影响了她养宠物的能力。"

**Memory-R1 记忆管理器操作（成功）：**

> **执行的操作：**
> • UPDATE："Joanna 对大多数爬行动物和带毛的动物过敏，这会导致她的脸浮肿发痒。尽管如此，她还是找到了其他获得快乐的方式。" -> "Joanna 对大多数爬行动物（包括乌龟和蟑螂）以及带毛的动物过敏，这会导致她的脸浮肿发痒。此外，她还对乌龟和蟑螂过敏，这影响了她养宠物的能力。"
> • UPDATE："Joanna 觉得乌龟很平和，并认为它们能带来平静与喜悦。" -> "Joanna 觉得乌龟很平和，并认为它们能带来平静与喜悦，但她对乌龟过敏。"

**讨论：**
原始记忆管理器（Memory Manager）在两个方面误解了新的过敏信息。首先，它将"对大多数爬行动物和带毛的动物过敏"与"对乌龟和蟑螂过敏"之间的差异视为过敏类型上的矛盾——未能认识到后者是对前者的更具体阐述，而非相互冲突的陈述。其次，它将 Joanna 对乌龟的喜爱解读为与她对乌龟过敏不相容，错误地认为情感上的依恋与身体上的限制无法共存。结果，它发出了一系列 `DELETE` 操作，随后又执行了一次 `ADD`，丢弃了宝贵的情感上下文，例如 Joanna 对乌龟的欣赏以及她对宠物的普遍热情。相比之下，经过强化学习（RL）微调的记忆管理器认识到这些信息是互补的：Joanna 喜欢乌龟，但因为过敏而无法饲养。它使用针对性的 `UPDATE` 操作相应地更新了相关记忆，既保留了事实准确性，也保留了情感上的细微差别。本案例展示了强化学习如何使模型更智能地对重叠和不断演进的信息进行推理，倾向于记忆整合而非碎片化。

### A.2 从原始大语言模型（LLM）到记忆蒸馏（Memory Distillation）的强化学习（RL）回答智能体

为说明经记忆蒸馏（Memory Distillation）的强化学习（RL）微调回答智能体（Answer Agent）如何提高答案准确率，我们在 LoCoMo 的一个代表性样本上比较了原始模型与强化学习微调模型的输出。提供给模型的提示词如图~图 11 所示。

**问题：** *John 住得离海滩近还是离山近？*

**原始模型输出（微调前）：**

> **答案：** 他住在山附近。

**Memory-R1 输出（经记忆蒸馏的强化学习微调后）：**

> **被选为相关的记忆：**
> • 2023 年 1 月 1 日晚上 8:30：John 满怀怀旧地记得小时候有一台胶片相机，并在海滩拍了很多照片。
> • 2023 年 5 月 25 日下午 1:24：John 分享了一张家人在一起的海滩照片，表达了一种有所作为的感受以及继续努力的承诺。
>
> **答案：** 海滩

**讨论：** 原始模型不加区分地消费了所有检索到的记忆，并默认回答"山"，这很可能受到了与登山相关的无关提及的影响。相比之下，Memory-R1 过滤掉了干扰项，只呈现出与海滩相关的记忆，并生成了正确答案。本案例凸显了记忆蒸馏（Memory Distillation）如何帮助模型丢弃噪声、聚焦于真实信号并提高事实准确性。

## 附录 B 数据集详情

### B.1 测试数据

**LoCoMo。**
LoCoMo（Maharana 等, 2024）是长期多会话对话的基准测试，其对话平均 300 轮次、9k 个 token，最多跨越 35 个会话。它是我们的主要实验数据集，我们在其上开展实验并报告详细结果。

**MSC。**
我们进一步在多会话聊天（Multi-Session Chat, MSC）数据集（Xu 等, 2021）上进行评估，该数据集包含跨越多个会话的开放域对话。遵循 MemGPT（Packer 等, 2023）的做法，我们使用经过修改、专门适配记忆增强评估场景的 MSC 版本，其中问题依赖于分布在较早会话中的信息。该数据集检验模型能否在时间上相互分隔的交互之间保持连续性。

**LongMemEval**
我们还在 LongMemEval（Wu 等, 2024）上进行评估，这是一个旨在测试大语言模型（LLM）长期记忆能力的基准测试。它涵盖多种任务，包括事实回忆、时间推理和实体跟踪，其中问题需要整合来自长而稀疏的上下文的信息。LongMemEval 通过强调超越以对话为中心的场景的更广泛泛化能力，与 LoCoMo 和 MSC 形成互补。

### B.2 训练数据

我们从 LoCoMo 多轮对话中分别为记忆管理器（Memory Manager）和回答智能体（Answer Agent）构建训练数据集。LoCoMo 数据集以 **CC BY-NC 4.0** 许可公开发布。我们为适配强化学习流程对其进行了轻微的对话分段修改，同时保留其原始许可条款，并仅将其用于非商业研究目的。本文中使用的所有其他数据集（MSC 和 LongMemEval）均为公开可获取的研究基准测试，并按照各自许可使用。

**记忆管理器训练数据。**
对于每一轮对话 $t$，GPT-4o-mini 根据前 24 轮构建一个时序记忆库。当前轮次 $t$ 与该快照融合以形成输入。与对记忆操作进行监督式标注不同，我们不提供显式标签（ADD、UPDATE、DELETE、NOOP）。相反，记忆管理器（Memory Manager）通过强化学习（RL）进行优化，其中下游回答智能体（Answer Agent）答案的正确性提供学习信号。完整流程见算法~算法 1。

**回答智能体训练数据。**
对于 LoCoMo 中的每个问题 $q$，我们使用检索增强生成（RAG）在时序记忆库上检索 60 条候选记忆。检索得到的集合与问题和真实答案配对，作为回答智能体（Answer Agent）的训练输入，回答智能体学习提炼相关条目并生成简洁、正确的回答。

```
算法 1  Memory-R1 训练的数据构建
输入：LoCoMo 多轮对话 𝒟
输出：记忆管理器的训练元组（对话轮次，时序记忆库，QA）
1  对 𝒟 中的每一段对话 d：
2    对 d 中的每一轮 t：
3      使用 GPT-4o-mini，基于前 50 轮构建一个时序记忆库
4      组合 (i) 时序记忆库、(ii) 当前轮次 t 和 (iii) 与 t 关联的任何 QA 对
5      将该组合包存储为单个训练元组
```

```
算法 2  回答智能体训练的数据构建
输入：LoCoMo 多轮对话 𝒟，训练好的记忆管理器
输出：回答智能体的训练元组（问题，检索到的记忆，真实答案）
1  对 𝒟 中的每一段对话 d：
2    使用记忆管理器跨轮次维护一个最新的记忆库
3  对 d 中的每个问题 q：
4    以问题 q 作为查询，从记忆库中为每个参与者检索最相关的前 30 条候选记忆
5    将 (i) 问题 q、(ii) 检索到的 60 条记忆和 (iii) 真实答案 a_gold 配对
6    将该三元组存储为单个训练元组，用于回答智能体的微调
```

## 附录 C 提示词

在构建我们的记忆管理器提示词、回答生成智能体提示词和 LLM-as-a-Judge 提示词时，我们改编了先前工作（Packer 等, 2023; Chhikara 等, 2025）所发布提示词中的部分元素。

### C.1 记忆管理器提示词

为训练记忆管理器（Memory Manager），我们使用一个详细的提示词，指示模型如何执行四种记忆操作：ADD、UPDATE、DELETE 和 NOOP。为便于阅读，完整提示词跨多个图呈现。

**记忆管理器提示词（第 1 部分）：概览与 ADD/UPDATE 指令**

```text
你是一个智能记忆管理器，负责管理系统的记忆。
你可以执行四种操作：（1）添加到记忆中，（2）更新记忆，（3）从记忆中删除，以及（4）不做改变。

基于上述四种操作，记忆将发生变化。

将新检索到的事实与现有记忆进行比较。对于每一个新事实，
决定是：
- ADD：将其作为新元素添加到记忆中
- UPDATE：更新现有的记忆元素
- DELETE：删除现有的记忆元素
- NONE：不做任何改变（如果该事实已存在或不相关）

1. **添加（Add）**：如果检索到的事实包含记忆中不存在的新信息，
   则必须通过在 id 字段中生成一个新的 ID 来添加它。

- 示例：
    旧记忆：
        [
            {"id" : "0", "text" : "用户是一名软件工程师"}
        ]
    检索到的事实：["名字是 John"]

    新记忆：
        {
            "memory" : [
                {"id" : "0", "text" : "用户是一名软件工程师", "event" : "NONE"},
                {"id" : "1", "text" : "名字是 John", "event" : "ADD"}
            ]
        }
2. **更新（Update）**：如果检索到的事实包含的信息已存在于记忆中，
   但信息完全不同，则必须对其进行更新。

如果检索到的事实包含与记忆表达相同含义的信息，则保留更详细的版本。

示例（a）——如果记忆中包含"用户喜欢打板球"，而检索到的事实是"喜欢和
朋友一起打板球"，则用检索到的事实更新该记忆。

示例（b）——如果记忆中包含"喜欢芝士披萨"，而检索到的事实是"热爱
芝士披萨"，则不要更新它，因为两者表达的是相同的信息。

重要提示：更新时，保持相同的 ID 并保留 old_memory。

- 示例：
    旧记忆：
        [
            {"id" : "0", "text" : "我真的很喜欢芝士披萨"},
            {"id" : "2", "text" : "用户喜欢打板球"}
        ]
    检索到的事实：["喜欢鸡肉披萨", "喜欢和朋友一起打板球"]

    新记忆：
        {
        "memory" : [
            {"id" : "0", "text" : "喜欢芝士和鸡肉披萨", "event" : "UPDATE",
             "old_memory" : "我真的很喜欢芝士披萨"},
            {"id" : "2", "text" : "喜欢和朋友一起打板球", "event" : "UPDATE",
             "old_memory" : "用户喜欢打板球"}
        ]
        }
```

*图注：记忆管理器提示词（第 1 部分）：概览与 ADD/UPDATE 操作指令。*

**记忆管理器提示词（第 2 部分）：DELETE/NO_OPERATION 指令**

```text
3. **删除（Delete）**：如果检索到的事实包含与记忆相矛盾的信息，则将其删除。
   删除时，返回相同的 ID——不要生成新的 ID。

- 示例：
    旧记忆：
        [
            {"id" : "1", "text" : "喜欢芝士披萨"}
        ]
    检索到的事实：["不喜欢芝士披萨"]

    新记忆：
        {
        "memory" : [
            {"id" : "1", "text" : "喜欢芝士披萨", "event" : "DELETE"}
        ]
        }

4. **无变化（No Change）**：如果检索到的事实已经存在，则不做任何改变。

- 示例：
    旧记忆：
        [
            {"id" : "0", "text" : "名字是 John"}
        ]
    检索到的事实：["名字是 John"]

    新记忆：
        {
        "memory" : [
            {"id" : "0", "text" : "名字是 John", "event" : "NONE"}
        ]
        }
```

*图注：记忆管理器提示词（第 2 部分）：DELETE/NO_OPERATION 指令。*

### C.2 回答智能体提示词

我们给出了在案例研究中用于指示回答智能体（Answer Agent）的完整提示词。该提示词定义了推理过程、记忆选择标准以及模型回答的格式要求。图~图 11 展示了完整的指令、上下文和具有代表性的检索记忆。

**完整提示词与检索到的记忆**

```text
你是一个智能记忆助手，负责从对话记忆中检索
准确的信息。

# 上下文（CONTEXT）：
你可以访问一段对话中两位说话者的记忆。
这些记忆包含带有时间戳的信息，可能与
回答问题相关。

# 指令（INSTRUCTIONS）：
1. 仔细分析两位说话者提供的所有记忆
2. 特别注意时间戳，以确定答案
3. 如果问题询问某个具体事件或事实，请寻找直接证据
4. 如果记忆中包含相互矛盾的信息，优先采用最新的记忆
5. 如果问题涉及时间指代（如"去年"、"两个月前"），
   请根据记忆中的时间戳计算实际日期。
6. 始终将相对时间指代转换为具体的日期、月份或年份。
7. 只关注记忆的内容。不要混淆人物姓名
8. 答案应少于 5-6 个词。
9. 重要：选出你认为对回答问题有用的记忆，
   并在回答问题之前将其输出。
10. 重要：在 **Answer:** 之后输出最终答案

# 方法（APPROACH，逐步思考）：
1. 检查所有相关记忆
2. 仔细检查时间戳
3. 寻找能回答问题的明确提及
4. 如有需要，转换相对时间指代
5. 构思一个简洁的答案
6. 复核答案的正确性
7. 确保最终答案具体明确
8. 在回答问题之前，先输出你认为重要的记忆

用户 John 的记忆：
- 2023 年 6 月 16 日晚上 7:20：John 对一次去加利福尼亚的度假有着特别的记忆，他在那里经历了
  绝美的日落和沿着海岸漫步的愉快夜晚，与亲人创造了有意义的回忆。
- 2023 年 4 月 10 日下午 6:13：John 探索了太平洋西北地区的海岸，并游览了一些国家
  公园，觉得大自然的美丽令人叹为观止。
- 2023 年 8 月 13 日下午 3:14：John 喜欢与家人一起度过户外时光，包括
  徒步、在公园里闲逛和野餐等活动。他也重视室内家庭活动，比如
  玩桌游和在家看电影之夜。
... （共提供了来自 John 记忆库的最相关的 30 条记忆）...

用户 Maria 的记忆：
- 2023 年 7 月 7 日下午 6:29：John 上周在他原来的住处遭遇了严重的洪水，由于
  基础设施薄弱，对房屋造成了重大损害。
- 2023 年 5 月 25 日下午 1:24：Maria 欣赏生活中微小而有意义的瞬间之美，这体现在
  她对 John 分享的一张家庭海滩照片的反应中。
- 2023 年 8 月 13 日下午 3:14：Maria 重视家庭团聚，并对
  John 及其家人喜欢一起做的活动感兴趣。
... （共提供了来自 Maria 记忆库的最相关的 30 条记忆）...

问题：John 住得离海滩近还是离山近？
```

*图注：案例研究中使用的提示词与检索到的记忆，展示了提供给模型的所有指令、上下文和记忆条目。*

### C.3 LLM-as-a-Judge（J）提示词

为评估生成答案的正确性，我们采用 LLM-as-a-Judge 提示词。要求评判模型根据与金标准答案的比较，将每个答案标注为 CORRECT 或 WRONG。完整的提示词模板如图~图 12 所示。

**LLM-as-a-Judge 提示词模板**

```text
你的任务是将一个问题的答案标注为 'CORRECT' 或 'WRONG'。
你将获得以下数据：
    （1）一个问题（由一位用户向另一位用户提出），
    （2）一个"金标准"（真实答案）答案，
    （3）一个生成的答案，
你需要将其评为 CORRECT 或 WRONG。

这个问题的目的在于询问某位用户基于其此前对话
应当了解的另一位用户的相关信息。

金标准答案通常是一个简洁且简短的答案，包含所指的主题，例如：
问题：你还记得我上次去夏威夷时买了什么吗？
金标准答案：一条贝壳项链

生成的答案可能更长，但你应该宽容评分——只要它涉及
与金标准答案相同的主题，就应计为 CORRECT。

对于与时间相关的问题，金标准答案将是一个具体的日期、月份或年份。生成的答案
可能包含相对指代（例如"上周二"），但你应该宽容处理——如果它指向
与金标准答案相同的时间段，就标记为 CORRECT，即使格式不同（例如
"May 7th"与"7 May"）。

现在到了真正的问题：
问题：{question}
金标准答案：{gold_answer}
生成的答案：{generated_answer}

首先，用一句话简要说明你的推理，然后以 CORRECT 或 WRONG 结尾。
你的回答中不要同时包含 CORRECT 和 WRONG，否则会破坏评估脚本。

以 JSON 格式返回标签，键为 "label"。
```

*图注：用于评估模型答案的 LLM-as-a-Judge 提示词。评判模型根据与金标准答案的比较，将每个生成的答案标注为 CORRECT 或 WRONG，并对处理时间指代和主题匹配给出了明确指令。*

---

## 附录 D 实现细节

我们在 LLaMA-3.1-8B-Instruct 以及 Qwen-2.5-3B、7B 和 14B-Instruct 模型上对 Memory-R1 进行微调，以评估其跨架构的鲁棒性。实验主要在 4 块 NVIDIA H100 GPU（每块 80GB）上进行，Qwen-2.5-14B 除外，它需要 8 块 GPU。总批次大小为 128，每块 GPU 的微批次大小为 2。最大提示长度和响应长度分别设置为 4096 和 2048 个 token。

用于记忆操作和记忆增强答案生成的提示词改编自（Chhikara 等, 2025）。强化学习微调使用 PPO（近端策略优化）和 GRPO（组相对策略优化）在 VERL 框架（Sheng 等, 2025）中完成。对于 PPO，actor 网络和 critic 网络以 $1\times10^{-6}$ 和 $1\times10^{-5}$ 的学习率联合训练，并采用恒定预热（constant warmup）调度。GRPO 仅通过分组回报归一化（grouped return normalization）更新 actor。

在 RL（强化学习）训练期间，我们使用 $\tau=1.0$ 的解码温度以鼓励探索并收集多样化的奖励信号，这有助于稳定策略学习。对于验证和测试，采用贪心解码（$\tau=0$）以确保输出确定性和一致的指标评估。

## 附录 E 算法

Memory-R1 的整体流程包含两个互补的过程，如算法 1（记忆库构建）和算法 2（记忆增强答案生成）所述。算法 1（记忆库构建）描述了系统如何在新的对话轮次到来时逐步构建和优化外部记忆库。对于每一次对话输入，大语言模型（LLM）提取关键信息，通过检索增强生成（RAG）从记忆库中检索语义相关的条目，并调用经 RL（强化学习）微调的记忆管理器（Memory Manager）将更新动作分类为 {ADD、UPDATE、DELETE、NOOP} 之一。根据所选择的动作，相应地更新记忆存储——插入新条目、将信息合并到现有条目中、剪除矛盾内容，或保持记忆不变。

算法 2（记忆增强答案生成）描述了系统如何利用构建好的记忆库来生成答案。给定一个输入问题，模型检索 top‑k 个相关记忆候选，将它们与问题拼接形成记忆增强的提示词，并应用回答智能体（Answer Agent）的记忆蒸馏（Memory Distillation）策略来筛选最相关的事实。随后，蒸馏后的记忆上下文连同查询一起被传递给回答智能体以生成最终响应，该响应被加入答案集合。这两个算法共同使 Memory-R1 能够联合管理记忆并生成记忆增强的答案。

Memory-R1 的训练分两个阶段进行，记忆管理器（Memory Manager）和回答智能体（Answer Agent）分别优化。在训练记忆管理器时，回答智能体被冻结，仅用于提供基于结果的奖励：如果所得记忆状态提升了回答智能体正确回答的能力，则管理器的操作会得到强化。相反，在训练回答智能体时，记忆管理器保持固定，以确保稳定的记忆输入。算法 3（Memory-R1 记忆管理器流程）展示了记忆管理器的这一过程：对话轮次被顺序处理，采样候选操作，更新记忆库，并基于下游答案的正确性应用策略梯度（通过 PPO 或 GRPO）。这种解耦的设置避免了归因歧义，同时仍允许两个组件在交替的训练阶段中共同适应。

```text
算法 1：通过记忆管理器构建记忆库

输入：多轮对话 D = { t_1, t_2, …, t_n }；初始空记忆库 M
输出：更新后的记忆库 M

过程 ConstructMemoryBank(D, M):
1   对于 D 中的每一轮对话 t_i ∈ D：
2       提取关键信息：f_i ← LLMExtract(t_i)
3       检索记忆：M_old ← TopK(f_i, M)
4       确定操作：
5       o_i ← MemoryManager(f_i, M_old)，其中 o_i ∈ {ADD, UPDATE, DELETE, NOOP}
6       若 o_i = ADD：
7           M ← M ∪ { f_i }
8       否则若 o_i = UPDATE：
9           M_tmp ← Merge(M_old, f_i)
10          M ← M ∖ M_old ∪ M_tmp
11      否则若 o_i = DELETE：
12          M ← M ∖ M_old
13      否则若 o_i = NOOP：
14          M ← M
15  返回 M
```

```text
算法 2：通过回答智能体进行记忆增强生成

输入：问题集 Q = {q_1, q_2, …, q_m}；记忆库 M；生成指令文本 t
输出：答案集 Â

过程 GenerateAnswers(Q, M, t):
1   Â ← {}
2   对于 Q 中的每一个问题 q_i ∈ Q：
3       M_ret ← TopK(q_i, M)
4       p_i ← Concat(t, q_i, M_ret)     // p_i 是记忆增强的提示词
5       M_distill, â_i ← AnswerAgent(p_i)
6       Â ← Â ∪ { â_i }
7   返回 Â
```

```text
算法 3：Memory-R1 记忆管理器流程

输入：由元组构成的数据集 D：对话轮次 ds、问答对 (q_i, a_i)；临时记忆库 M；
      记忆管理器大语言模型 ℒ_m；回答大语言模型 ℒ_a；奖励函数 ℱ；生成指令文本 t
输出：微调后的记忆管理器大语言模型 ℒ_m

过程 TrainMemoryManager(D, ℒ_m, ℒ_a, ℱ):
1   对于 D 中的每一个元组 (ds, q_i, a_i) ∈ D：
2       M ← {}
3       对于 d_i ∈ ds：
4           事实提取：f_i ← LLMExtract(d_i)
5           记忆检索：M_ret ← TopK(f_i, M)
6           确定操作：o_i ~ ℒ_m(f_i, M_ret)
7           若 o_i = ADD：
8               M ← M ∪ { f_i }
9           否则若 o_i = UPDATE：
10              M_tmp ← Merge(M_ret, f_i)
11              M ← M ∪ M_tmp
12          否则若 o_i = DELETE：
13              M ← M ∖ M_ret
14          否则若 o_i = NOOP：
15              M ← M
16      获取上下文：C_ret ← TopK(q_i, M)
17      更新提示词：p_i ← Concat(t, q_i, C_ret)
18      获取响应：r_i ~ ℒ_a(p_i)
19      策略更新：ℒ_m ← RL_step(ℒ_m, ℱ, a_i, r_i)，
20      其中 RL ∈ {PPO, GRPO}
21  返回 ℒ_m
```

## 附录 F 扩展结果与类型级分析

表 3 和表 4 在 LoCoMo 和 LongMemEval 基准测试上提供了详细的类型级评估。在 LoCoMo 上（表 3），Memory-R1 在所有推理类型上都取得了一致的改进，其中在多跳（multi-hop）和时间（temporal）问题上的提升最大，证实了其维护和整合长程信息的能力。

在 LongMemEval 上（表 4），改进在多会话（multi-session）场景中最为显著，因为在这些场景中，跨越时间上相距遥远的交互的连续性至关重要。Memory-R1 在需要事实回忆（SSU）和时间推理（TR）的任务上显示出显著增益，同时在知识更新（KU）和开放域问答（open-domain QA）方面也带来稳定的改进。在各种推理类型中，GRPO 通常优于 PPO，尤其是在涉及对多个或含噪记忆条目进行推理的场景中。

除类型级分析外，表 5 报告了在 LongMemEval 基准测试上的整体性能，包括所有基线（baseline）方法以及 Memory-R1 的各个变体。重要的是，Memory-R1 仅在 LoCoMo 数据集上进行微调，并在未经任何额外训练的情况下在 LongMemEval 上评估。尽管处于这种零样本迁移（zero-shot transfer）设置，Memory-R1-GRPO 在 LLaMA-3.1-8B 和 Qwen-2.5-7B 两种骨干模型上都优于所有基线系统。总之，这些结果补充了实验部分的主要发现，进一步证明 Memory-R1 在推理类型、模型家族和基准测试任务上具有稳健的泛化（generalization）能力。

**表 3**：以 Qwen-2.5 模型家族为骨干在 LoCoMo 基准测试上对 Memory-R1 的扩展评估。结果按问题类型（Single-Hop、Multi-Hop、Open-Domain、Temporal）及整体性能报告。最佳分数以粗体突出显示。

| Model | Method | Single Hop F1↑ | Single Hop B1↑ | Single Hop J↑ | Multi-Hop F1↑ | Multi-Hop B1↑ | Multi-Hop J↑ | Open Domain F1↑ | Open Domain B1↑ | Open Domain J↑ | Temporal F1↑ | Temporal B1↑ | Temporal J↑ | Overall F1↑ | Overall B1↑ | Overall J↑ |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| Qwen 2.5-3B | BASE | 19.82 | 15.78 | 46.44 | 11.57 | 10.22 | 24.10 | 25.37 | 20.04 | 45.67 | 28.94 | 24.19 | 29.46 | 24.18 | 19.46 | 41.24 |
| Qwen 2.5-3B | PPO | 28.60 | 19.02 | **50.63** | **26.57** | **22.72** | 40.96 | 41.06 | 35.60 | 58.73 | 43.92 | 29.73 | 50.00 | 38.42 | 30.59 | 54.40 |
| Qwen 2.5-3B | GRPO | **30.10** | **20.00** | 49.37 | 25.29 | 22.69 | **44.58** | **43.01** | **37.39** | **65.06** | **47.69** | **33.36** | **50.00** | **40.45** | **32.48** | **57.92** |
| Qwen 2.5-7B | BASE | 23.61 | 17.78 | 60.67 | 17.86 | 14.40 | 43.37 | 31.39 | 24.34 | **65.75** | 32.66 | 27.51 | 40.31 | 29.36 | 23.14 | **58.38** |
| Qwen 2.5-7B | PPO | **34.92** | **25.69** | **59.00** | 25.30 | **22.66** | 42.17 | 43.51 | 38.00 | 65.34 | 42.52 | 30.10 | **41.86** | 40.59 | 33.21 | 58.07 |
| Qwen 2.5-7B | GRPO | 33.98 | 25.54 | 58.16 | **25.50** | 21.63 | **46.99** | **44.72** | **48.99** | 64.65 | **43.54** | **35.52** | 39.92 | **41.31** | **34.74** | 57.46 |
| Qwen-2.5-14B | BASE | 34.60 | 26.82 | 55.23 | 24.24 | 21.45 | 38.55 | 39.79 | 34.53 | 56.95 | 34.98 | 29.39 | 33.33 | 36.91 | 31.28 | 50.80 |
| Qwen-2.5-14B | PPO | 37.59 | **31.92** | 63.18 | **28.21** | **24.57** | **50.60** | **48.46** | **42.44** | **72.76** | 43.78 | 34.73 | 50.78 | **44.26** | **37.86** | **65.26** |
| Qwen-2.5-14B | GRPO | **38.32** | 30.64 | **63.18** | 22.71 | 20.40 | 42.17 | 46.70 | 41.70 | 67.13 | **50.50** | **36.60** | **60.47** | 44.40 | 37.32 | 63.50 |

**表 4**：使用 LLaMA 和 Qwen 骨干在 LongMemEval 基准测试上对 Memory-R1 的扩展评估。每个单元格显示给定模型-方法组合的 F1/B1/J，以一位小数精度报告。任务类型缩写为：SSU = Single-Session-User，SSP = Single-Session-Preference，OD = Open Domain，MS = Multi-Session，KU = Knowledge Update，TR = Temporal Reasoning，O = Overall。每个任务行中每个指标（F1、B1、J）的最佳值以粗体突出显示。

| Task | LLaMA-3.1-8B BASE | LLaMA-3.1-8B PPO | LLaMA-3.1-8B GRPO | Qwen-2.5-7B BASE | Qwen-2.5-7B PPO | Qwen-2.5-7B GRPO |
|---|---|---|---|---|---|---|
| SSU (F1/B1/J) | 61.9/53.2/80.0 | **78.9**/75.6/**87.1** | 76.0/70.3/**87.1** | 64.4/54.6/90.0 | 70.8/65.5/80.0 | **80.9**/**76.3**/**91.4** |
| SSP (F1/B1/J) | 7.4/0.1/46.7 | 9.6/1.6/50.0 | **11.5**/**3.8**/**63.3** | 13.9/**2.5**/53.3 | **14.9**/2.2/**66.7** | 12.6/2.0/**66.7** |
| OD (F1/B1/J) | 17.9/16.6/19.6 | 30.6/24.6/33.9 | **31.2**/25.3/**33.9** | 14.1/14.4/16.1 | 23.5/21.1/19.6 | **26.8**/**23.0**/26.8 |
| MS (F1/B1/J) | 20.8/19.6/33.1 | 43.1/43.6/54.1 | **50.0**/**48.1**/**57.9** | 30.2/26.9/54.9 | 32.4/35.1/36.1 | **51.7**/**48.5**/**63.2** |
| KU (F1/B1/J) | 36.0/27.9/51.3 | **46.4**/43.1/55.1 | 38.5/35.5/52.6 | 40.5/33.5/59.0 | 52.3/48.2/65.4 | **54.4**/**51.3**/**65.4** |
| TR (F1/B1/J) | 34.0/23.1/42.1 | 37.0/29.2/**49.6** | **41.5**/**30.3**/45.1 | 36.5/24.5/**44.4** | **38.1**/**26.3**/38.4 | 35.1/25.8/41.4 |
| O (F1/B1/J) | 31.3/25.0/44.2 | 43.6/**39.5**/55.2 | **45.2**/39.3/**55.4** | 35.5/28.3/53.2 | 40.3/35.5/47.4 | **46.7**/**41.1**/**57.8** |

**表 5**：在 LongMemEval 基准测试上的整体结果。我们报告所有六个评估维度的平均分数。最佳结果以**粗体**标记。

| Base Model | Method | Overall F1↑ | Overall B1↑ | Overall J↑ |
|---|---|---|---|---|
| LLaMA-3.1-8B | LoCoMo (RAG) | 20.55 | 15.17 | 21.00 |
| LLaMA-3.1-8B | A-Mem | 38.36 | 33.30 | 54.20 |
| LLaMA-3.1-8B | Mem0 | 31.41 | 21.69 | 41.20 |
| LLaMA-3.1-8B | Memory-SFT | 43.89 | 36.72 | 54.80 |
| LLaMA-3.1-8B | Memory-R1-PPO | 43.60 | **39.50** | 55.20 |
| LLaMA-3.1-8B | Memory-R1-GRPO | **45.20** | 39.30 | **55.40** |
| Qwen-2.5-7B | LoCoMo (RAG) | 18.27 | 14.57 | 22.20 |
| Qwen-2.5-7B | A-Mem | 41.55 | 36.58 | 54.80 |
| Qwen-2.5-7B | Mem0 | 38.44 | 34.53 | 46.80 |
| Qwen-2.5-7B | Memory-SFT | 43.16 | 35.04 | 54.80 |
| Qwen-2.5-7B | Memory-R1-PPO | 40.30 | 35.50 | 47.40 |
| Qwen-2.5-7B | Memory-R1-GRPO | **46.70** | **41.10** | **57.80** |

注：表中带底纹的行为 Memory-R1 变体（Memory-R1-PPO 与 Memory-R1-GRPO）。

## 附录 G 延迟分析

我们提供详细的延迟分析，以更好地理解 Memory-R1 及其各个组件的效率特性。所有延迟结果均使用中位数（p50）和尾部（p95）推理时间来报告，测量覆盖流程的三个组件：记忆管理器（Memory Manager）、记忆检索（Memory Search）和回答智能体（Answer Agent）。我们在 LLaMA-3.1-8B 和 Qwen-2.5-7B 两种骨干模型上比较基础模型、PPO 训练变体和 GRPO 训练变体。

#### 整体趋势

在两个模型家族中，尽管 Memory-R1 引入了显式的记忆管理和推理组件，但并未产生过高的延迟开销。在许多情况下，GRPO 训练的变体比基础模型和 PPO 变体都实现了更低的尾部延迟，表明强化学习（RL）不仅能提升准确率，还能提高推理效率。

#### 记忆管理器延迟

对于记忆管理器（Memory Manager）组件，Base、PPO 和 GRPO 变体之间的延迟保持相对稳定。在 LLaMA-3.1-8B 上，中位延迟狭窄地处于 1.98 s 至 2.17 s 之间，p95 延迟约为 3.4-3.6 s。在 Qwen-2.5-7B 上也观察到类似行为，所有变体的 p50 延迟均保持在 1.4 s 以下。这些结果表明，RL（强化学习）微调并未显著增加记忆操作选择的计算成本。

#### 记忆检索延迟

记忆检索（Memory Search）在所有设置下均表现出持续较低的延迟。在两种骨干模型上，中位延迟均保持在 0.35 s 以下，p95 延迟均保持在 0.65 s 以下。Base、PPO 和 GRPO 变体之间的差异极小，表明下游准确率的提升并非由更昂贵的检索操作所驱动。

#### 回答智能体延迟

回答智能体（Answer Agent）在各方法之间表现出最显著的延迟差异。在 LLaMA-3.1-8B 上，GRPO 训练的回答智能体实现了显著更低的中位延迟和尾部延迟，其 p50 和 p95 分别为 0.34 s 和 0.67 s，而基础模型为 0.65 s 和 3.07 s，PPO 为 0.91 s 和 4.67 s。在 Qwen-2.5-7B 上也呈现类似模式，GRPO 将 p95 延迟降至 0.83 s，而基础模型为 1.06 s，PPO 为 2.60 s。这种降低表明，GRPO 在答案生成过程中鼓励更简洁、更高效的推理路径。

#### 准确率-延迟关系

图 13 和图 14 进一步展示了各组件之间准确率与延迟的关系。与以检索为主的流程不同，Memory-R1 在降低中位延迟和尾部延迟的同时实现了更高的准确率。这种行为表明这是一种帕累托改进（Pareto improvement）而非权衡取舍：学习到的记忆蒸馏（Memory Distillation）和策略优化使模型能够在不牺牲正确性的前提下更高效地进行推理。

总体而言，这些结果表明，Memory-R1 除提升准确率外还提高了推理效率，尤其是在回答智能体（Answer Agent）组件中；并且强化学习（RL）能够带来更精简的推理行为，而非增加计算成本。

![图 13：在 LLaMA-3.1-8B-Instruct 上各流程组件的延迟-准确率比较。图中各点显示基础模型和 RL（强化学习）训练变体（PPO、GRPO）的中位（p50）和尾部（p95）延迟与准确率（F1、BLEU-1 和 LLM-as-a-Judge）的对比。](Memory-R1_images/LLaMA-31-8B_latency_accuracy.png)

![图 14：在 Qwen-2.5-7B-Instruct 上各流程组件的延迟-准确率比较。图中各点表示基础模型和 RL（强化学习）训练变体（PPO、GRPO）的中位（p50）和尾部（p95）延迟与准确率的对比。](Memory-R1_images/Qwen-25-7B_latency_accuracy.png)

---

## 参考文献

1. AIOS Foundation(2024). AIOS Foundation. 2024. Aios agent sdk: Memory api. https://docs.aios.foundation/aios-docs/aios-agent-sdk/memory-api. Accessed: 2025-08-29.

2. Brown et al.(2020). Tom B. Brown, Benjamin Mann, Nick Ryder, Melanie Subbiah, Jared Kaplan, Prafulla Dhariwal, Arvind Neelakantan, Pranav Shyam, Girish Sastry, Amanda Askell, Sandhini Agarwal, Ariel Herbert-Voss, Gretchen Krueger, Tom Henighan, Rewon Child, Aditya Ramesh, Daniel M. Ziegler, Jeffrey Wu, Clemens Winter, and 12 others. 2020. Language models are few-shot learners. Preprint, arXiv:2005.14165.

3. Chhikara et al.(2025). Prateek Chhikara, Dev Khant, Saket Aryan, Taranjeet Singh, and Deshraj Yadav. 2025. Mem0: Building production-ready ai agents with scalable long-term memory. arXiv preprint arXiv:2504.19413.

4. Chowdhery et al.(2022). Aakanksha Chowdhery, Sharan Narang, Jacob Devlin, Maarten Bosma, Gaurav Mishra, Adam Roberts, Paul Barham, Hyung Won Chung, Charles Sutton, Sebastian Gehrmann, Parker Schuh, Kensen Shi, Sasha Tsvyashchenko, Joshua Maynez, Abhishek Rao, Parker Barnes, Yi Tay, Noam Shazeer, Vinodkumar Prabhakaran, and 48 others. 2022. Palm: Scaling language modeling with pathways. Preprint, arXiv:2204.02311.

5. Du et al.(2025). Yiming Du, Wenyu Huang, Danna Zheng, Zhaowei Wang, Sebastien Montella, Mirella Lapata, Kam-Fai Wong, and Jeff Z. Pan. 2025. Rethinking memory in ai: Taxonomy, operations, topics, and future directions. Preprint, arXiv:2505.00675.

6. Fan et al.(2025). Siqi Fan, Xiusheng Huang, Yiqun Yao, Xuezhi Fang, Kang Liu, Peng Han, Shuo Shang, Aixin Sun, and Yequan Wang. 2025. If an llm were a character, would it know its own story? evaluating lifelong learning in llms. arXiv preprint arXiv:2503.23514.

7. Fei et al.(2023). Weizhi Fei, Xueyan Niu, Pingyi Zhou, Lu Hou, Bo Bai, Lei Deng, and Wei Han. 2023. Extending context window of large language models via semantic compression. Preprint, arXiv:2312.09571.

8. Goodyear et al.(2025). Lyle Goodyear, Rachel Guo, and Ramesh Johari. 2025. The effect of state representation on llm agent behavior in dynamic routing games. arXiv preprint arXiv:2506.15624.

9. Jin et al.(2025). Bowen Jin, Hansi Zeng, Zhenrui Yue, Jinsung Yoon, Sercan Arik, Dong Wang, Hamed Zamani, and Jiawei Han. 2025. Search-r1: Training llms to reason and leverage search engines with reinforcement learning. arXiv preprint arXiv:2503.09516.

10. Lee et al.(2024). Tzu-Wei Lee, Chenguang Zhu, Shuohang Sun, Zijian Wang, Huayi Xu, Xi Victoria Lin, Ahmed Hassan Awadallah, Ziwei Liu, Rishabh Singh, and Pengcheng Liu. 2024. Readagent: Memory-augmented tool-using llm agents with long-term memory. arXiv preprint arXiv:2404.02396.

11. Liu et al.(2023). Nelson F. Liu, Kevin Lin, John Hewitt, Ashwin Paranjape, Michele Bevilacqua, Fabio Petroni, and Percy Liang. 2023. Lost in the middle: How language models use long contexts. Preprint, arXiv:2307.03172.

12. Maharana et al.(2024). Adyasha Maharana, Dong-Ho Lee, Sergey Tulyakov, Mohit Bansal, Francesco Barbieri, and Yuwei Fang. 2024. Evaluating very long-term conversational memory of llm agents. arXiv preprint arXiv:2402.17753.

13. Martin(1983). James Martin. 1983. Managing the Data-base Environment. Prentice-Hall, Englewood Cliffs, New Jersey.

14. Modarressi et al.(2024). Ali Modarressi, Abdullatif K"oksal, Ayyoob Imani, Mohsen Fayyaz, and Hinrich Sch"utze. 2024. Memllm: Finetuning llms to use an explicit read-write memory. arXiv preprint arXiv:2404.11672.

15. OpenAI et al.(2024). OpenAI, Josh Achiam, Steven Adler, Sandhini Agarwal, Lama Ahmad, Ilge Akkaya, Florencia Leoni Aleman, Diogo Almeida, Janko Altenschmidt, Sam Altman, Shyamal Anadkat, Red Avila, Igor Babuschkin, Suchir Balaji, Valerie Balcom, Paul Baltescu, Haiming Bao, Mohammad Bavarian, Jeff Belgum, and 224 others. 2024. Gpt-4 technical report. Preprint, arXiv:2303.08774.

16. Ouyang et al.(2022). Long Ouyang, Jeff Wu, Xu Jiang, Diogo Almeida, Carroll L. Wainwright, Pamela Mishkin, Chong Zhang, Sandhini Agarwal, Katarina Slama, Alex Ray, John Schulman, Jacob Hilton, Fraser Kelton, Luke Miller, Maddie Simens, Amanda Askell, Peter Welinder, Paul Christiano, Jan Leike, and Ryan Lowe. 2022. Training language models to follow instructions with human feedback. Preprint, arXiv:2203.02155.

17. Packer et al.(2023). Charles Packer, Vivian Fang, Shishir_G Patil, Kevin Lin, Sarah Wooders, and Joseph_E Gonzalez. 2023. Memgpt: Towards llms as operating systems.

18. Pan et al.(2025). Zhuoshi Pan, Qianhui Wu, Huiqiang Jiang, Xufang Luo, Hao Cheng, Dongsheng Li, Yuqing Yang, Chin-Yew Lin, H Vicky Zhao, Lili Qiu, and 1 others. 2025. On memory construction and retrieval for personalized conversational agents. arXiv preprint arXiv:2502.05589.

19. Qian et al.(2025). Cheng Qian, Emre Can Acikgoz, Qi He, Hongru Wang, Xiusi Chen, Dilek Hakkani-Tür, Gokhan Tur, and Heng Ji. 2025. Toolrl: Reward is all tool learning needs. Preprint, arXiv:2504.13958.

20. Qwen et al.(2025). Qwen, :, An Yang, Baosong Yang, Beichen Zhang, Binyuan Hui, Bo Zheng, Bowen Yu, Chengyuan Li, Dayiheng Liu, Fei Huang, Haoran Wei, Huan Lin, Jian Yang, Jianhong Tu, Jianwei Zhang, Jianxin Yang, Jiaxi Yang, Jingren Zhou, and 25 others. 2025. Qwen2.5 technical report. Preprint, arXiv:2412.15115.

21. Rasmussen et al.(2025). Preston Rasmussen, Pavlo Paliychuk, Travis Beauvais, Jack Ryan, and Daniel Chalef. 2025. Zep: a temporal knowledge graph architecture for agent memory. arXiv preprint arXiv:2501.13956.

22. Salama et al.(2025). Rana Salama, Jason Cai, Michelle Yuan, Anna Currey, Monica Sunkara, Yi Zhang, and Yassine Benajiba. 2025. Meminsight: Autonomous memory augmentation for llm agents. Preprint, arXiv:2503.21760.

23. Schick et al.(2023). Timo Schick, Jane Dwivedi-Yu, Roberto Dessì, Roberta Raileanu, Maria Lomeli, Luke Zettlemoyer, Nicola Cancedda, and Thomas Scialom. 2023. Toolformer: Language models can teach themselves to use tools. Preprint, arXiv:2302.04761.

24. Schulman et al.(2017). John Schulman, Filip Wolski, Prafulla Dhariwal, Alec Radford, and Oleg Klimov. 2017. Proximal policy optimization algorithms. arXiv preprint arXiv:1707.06347.

25. Shao et al.(2024). Zhihong Shao, Peiyi Wang, Qihao Zhu, Runxin Xu, Junxiao Song, Xiao Bi, Haowei Zhang, Mingchuan Zhang, YK Li, and 1 others. 2024. Deepseekmath: Pushing the limits of mathematical reasoning in open language models. arXiv preprint arXiv:2402.03300.

26. Sheng et al.(2025). Guangming Sheng, Chi Zhang, Zilingfeng Ye, Xibin Wu, Wang Zhang, Ru Zhang, Yanghua Peng, Haibin Lin, and Chuan Wu. 2025. Hybridflow: A flexible and efficient rlhf framework. In Proceedings of the Twentieth European Conference on Computer Systems, pages 1279–1297.

27. Song et al.(2025). Huatong Song, Jinhao Jiang, Yingqian Min, Jie Chen, Zhipeng Chen, Wayne Xin Zhao, Lei Fang, and Ji-Rong Wen. 2025. R1-searcher: Incentivizing the search capability in llms via reinforcement learning. arXiv preprint arXiv:2503.05592.

28. Song et al.(2024). Yifan Song, Da Yin, Xiang Yue, Jie Huang, Sujian Li, and Bill Yuchen Lin. 2024. Trial and error: Exploration-based trajectory optimization for llm agents. Preprint, arXiv:2403.02502.

29. Sulemani(2021). Maryam Sulemani. 2021. Crud operations explained: Create, read, update, delete. https://example.com/your-link-here. Accessed: 2021-12-14.

30. Tresp et al.(2023). Volker Tresp, Sahand Sharifzadeh, Hang Li, Dario Konopatzki, and Yunpu Ma. 2023. The tensor brain: A unified theory of perception, memory, and semantic decoding. Neural Computation, 35(2):156–227.

31. Wang et al.(2024). Cangqing Wang, Yutian Yang, Ruisi Li, Dan Sun, Ruicong Cai, Yuzhu Zhang, Chengqian Fu, and Lillian Floyd. 2024. Adapting llms for efficient context processing through soft prompt compression. Preprint, arXiv:2404.04997.

32. Wang et al.(2025). Hongru Wang, Cheng Qian, Wanjun Zhong, Xiusi Chen, Jiahao Qiu, Shijue Huang, Bowen Jin, Mengdi Wang, Kam-Fai Wong, and Heng Ji. 2025. Acting less is reasoning more! teaching model to act efficiently. Preprint, arXiv:2504.14870.

33. Wei et al.(2025). Zhepei Wei, Wenlin Yao, Yao Liu, Weizhi Zhang, Qin Lu, Liang Qiu, Changlong Yu, Puyang Xu, Chao Zhang, Bing Yin, Hyokun Yun, and Lihong Li. 2025. Webagent-r1: Training web agents via end-to-end multi-turn reinforcement learning. Preprint, arXiv:2505.16421.

34. Wu et al.(2024). Di Wu, Hongwei Wang, Wenhao Yu, Yuwei Zhang, Kai-Wei Chang, and Dong Yu. 2024. Longmemeval: Benchmarking chat assistants on long-term interactive memory. arXiv preprint arXiv:2410.10813.

35. Xiong et al.(2025). Zidi Xiong, Yuping Lin, Wenya Xie, Pengfei He, Jiliang Tang, Himabindu Lakkaraju, and Zhen Xiang. 2025. How memory management impacts llm agents: An empirical study of experience-following behavior. arXiv preprint arXiv:2505.16067.

36. Xu et al.(2021). Jing Xu, Arthur Szlam, and Jason Weston. 2021. Beyond goldfish memory: Long-term open-domain conversation. arXiv preprint arXiv:2107.07567.

37. Xu et al.(2025). Wujiang Xu, Kai Mei, Hang Gao, Juntao Tan, Zujie Liang, and Yongfeng Zhang. 2025. A-mem: Agentic memory for llm agents. Preprint, arXiv:2502.12110.

38. Yao et al.(2023). Shunyu Yao, Jeffrey Zhao, Dian Yu, Nan Du, Izhak Shafran, Karthik Narasimhan, and Yuan Cao. 2023. React: Synergizing reasoning and acting in language models. Preprint, arXiv:2210.03629.

39. Yu et al.(2025). Lingfan Yu, Jinkun Lin, and Jinyang Li. 2025. Stateful large language model serving with pensieve. In Proceedings of the Twentieth European Conference on Computer Systems, pages 144–158.

40. Zhang et al.(2024). Zeyu Zhang, Quanyu Dai, Xiaohe Bo, Chen Ma, Rui Li, Xu Chen, Jieming Zhu, Zhenhua Dong, and Ji-Rong Wen. 2024. A survey on the memory mechanism of large language model based agents. ACM Transactions on Information Systems.

41. Zhong et al.(2024). Yikang Zhong, Ruiqi Fan, Yuhuai Wu, Tatsunori Hashimoto, Yuhuai Wu, and Percy Liang. 2024. Memorybank: Lifelong memory for llm agents. arXiv preprint arXiv:2404.17445.
