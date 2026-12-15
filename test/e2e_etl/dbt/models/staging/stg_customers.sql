select
    customer_id,
    customer_code,
    full_name,
    city,
    country,
    signup_date,
    status,
    loyalty_tier,
    credit_limit
from {{ source('e2e_ods', 'customers') }}
