{{ config(materialized='table') }}

select
    c.customer_id,
    c.customer_code,
    c.full_name,
    c.city,
    c.country,
    r.region,
    r.sub_region,
    c.status,
    c.loyalty_tier,
    c.credit_limit,
    c.signup_date
from {{ ref('stg_customers') }} c
left join {{ source('e2e_ods', 'regions') }} r
    on r.country = c.country
